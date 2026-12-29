package provider

import (
	"fmt"
	"reflect"
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework-jsontypes/jsontypes"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/lmnr-ai/terraform-provider-lmnr/internal/client"
)

const signalSchema = `
  structured_output = jsonencode({
    type       = "object"
    properties = { failed = { type = "boolean" } }
    required   = ["failed"]
  })
`

func TestAccSignalResourceLifecycle(t *testing.T) {
	api, baseURL := newFakeAPI(t)
	const address = "lmnr_signal.test"

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				// Server defaults for trigger, filters, and mode.
				Config: providerConfig(baseURL) + `
resource "lmnr_signal" "test" {
  name        = "Failure detector"
  prompt      = "Identify failures"
  sample_rate = 50
` + signalSchema + `}`,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttrSet(address, "id"),
					resource.TestCheckResourceAttr(address, "project_id", fakeProjectID),
					resource.TestCheckResourceAttr(address, "mode", "realtime"),
					resource.TestCheckResourceAttr(address, "disabled", "false"),
					resource.TestCheckResourceAttr(address, "sample_rate", "50"),
					resource.TestCheckResourceAttr(address, "trigger.type", "rootSpanFinished"),
					resource.TestCheckResourceAttr(address, "filters.#", "1"),
					resource.TestCheckResourceAttr(address, "filters.0.column", "total_token_count"),
					resource.TestCheckResourceAttr(address, "filters.0.value", "1000"),
					resource.TestCheckResourceAttr(address, "version", "1"),
					func(*terraform.State) error {
						body := api.lastRequest("POST", "/v1/signals")
						if _, ok := body["llmProfileId"]; ok {
							return fmt.Errorf("create sent llmProfileId without configuration: %#v", body)
						}
						return nil
					},
				),
			},
			{
				Config: providerConfig(baseURL) + `
resource "lmnr_signal" "test" {
  name     = "Failure detector v2"
  prompt   = "Identify failures"
  mode     = "batch"
  disabled = true
  trigger = {
    type       = "spanName"
    span_names = ["agent.run"]
  }
  filters = [
    { column = "status", operator = "eq", value = "error" },
    { column = "tags", operator = "includes", values = ["prod", "beta"] },
    { column = "total_token_count", operator = "gte", value = "250" },
  ]
` + signalSchema + `}`,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(address, "name", "Failure detector v2"),
					resource.TestCheckNoResourceAttr(address, "sample_rate"),
					resource.TestCheckResourceAttr(address, "trigger.span_names.0", "agent.run"),
					resource.TestCheckResourceAttr(address, "filters.#", "3"),
					resource.TestCheckResourceAttr(address, "filters.1.values.#", "2"),
					resource.TestCheckResourceAttr(address, "version", "2"),
					func(*terraform.State) error {
						body := api.lastRequest("PATCH", "/v1/signals/")
						if value, ok := body["sampleRate"]; !ok || value != nil {
							return fmt.Errorf("sampleRate = %#v, want explicit null", body["sampleRate"])
						}
						want := []any{
							map[string]any{"column": "status", "operator": "eq", "value": "error"},
							map[string]any{"column": "tags", "operator": "includes", "value": []any{"prod", "beta"}},
							map[string]any{"column": "total_token_count", "operator": "gte", "value": "250"},
						}
						if !reflect.DeepEqual(body["filters"], want) {
							return fmt.Errorf("filters = %#v", body["filters"])
						}
						if !reflect.DeepEqual(body["trigger"], map[string]any{"type": "spanName", "spanNames": []any{"agent.run"}}) {
							return fmt.Errorf("trigger = %#v", body["trigger"])
						}
						return nil
					},
				),
			},
			{
				ResourceName:      address,
				ImportState:       true,
				ImportStateVerify: true,
				// The API doesn't return it, so an import can't know the configured one.
				ImportStateVerifyIgnore: []string{"mode"},
			},
			{
				// Removing trigger and filters restores the defaults; an empty list clears filters.
				Config: providerConfig(baseURL) + `
resource "lmnr_signal" "test" {
  name    = "Failure detector v2"
  prompt  = "Identify failures"
  filters = []
` + signalSchema + `}`,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(address, "trigger.type", "rootSpanFinished"),
					resource.TestCheckResourceAttr(address, "filters.#", "0"),
					resource.TestCheckResourceAttr(address, "mode", "realtime"),
				),
			},
		},
	})
}

func TestAccSignalResourceModeOnOlderServer(t *testing.T) {
	api, baseURL := newFakeAPI(t)
	api.returnsMode = true
	config := func(mode string) string {
		return providerConfig(baseURL) + fmt.Sprintf(`
resource "lmnr_signal" "test" {
  name   = "Failure detector"
  prompt = "Identify failures"
  mode   = %q
`, mode) + signalSchema + `}
data "lmnr_signal" "test" {
  name = lmnr_signal.test.name
}`
	}

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: config("batch"),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("lmnr_signal.test", "mode", "batch"),
					resource.TestCheckResourceAttr("data.lmnr_signal.test", "mode", "batch"),
				),
			},
			{ResourceName: "lmnr_signal.test", ImportState: true, ImportStateVerify: true},
			{
				Config: config("realtime"),
				Check:  resource.TestCheckResourceAttr("lmnr_signal.test", "mode", "realtime"),
			},
		},
	})
}

func TestAccSignalResourceKeepsConfiguredSchema(t *testing.T) {
	_, baseURL := newFakeAPI(t)
	config := func(description string) string {
		return providerConfig(baseURL) + fmt.Sprintf(`
resource "lmnr_signal" "test" {
  name   = "Failure detector"
  prompt = "Identify failures"
  structured_output = jsonencode({
    type                 = "object"
    properties           = { failed = { type = "boolean", description = %q } }
    required             = ["failed"]
    additionalProperties = false
  })
}`, description)
	}

	// Each step also fails if a plan after its apply is not empty.
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{Config: config("")},
			{
				Config: config("Whether it failed"),
				Check:  resource.TestMatchResourceAttr("lmnr_signal.test", "structured_output", regexp.MustCompile("Whether it failed")),
			},
		},
	})
}

func TestSignalStructuredOutput(t *testing.T) {
	const configured = `{"type":"object","properties":{"a":{"type":"string","description":""}},"required":["a"],"additionalProperties":false}`
	cases := map[string]struct{ server, want string }{
		"same meaning keeps the configured text": {
			server: `{"type":"object","properties":{"a":{"type":"string"}},"required":["a"]}`,
			want:   configured,
		},
		"a change made elsewhere shows as drift": {
			server: `{"properties":{"a":{"type":"number"}},"required":["a"],"type":"object"}`,
			want:   `{"properties":{"a":{"type":"number"}},"required":["a"],"type":"object"}`,
		},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			got := signalStructuredOutput(&client.Signal{StructuredOutput: []byte(tc.server)}, jsontypes.NewNormalizedValue(configured))
			if got.ValueString() != tc.want {
				t.Errorf("signalStructuredOutput() = %s, want %s", got.ValueString(), tc.want)
			}
		})
	}
}

func TestSignalMode(t *testing.T) {
	cases := map[string]struct {
		server string
		prior  types.String
		want   string
	}{
		"server value wins":                  {server: "batch", prior: types.StringValue("realtime"), want: "batch"},
		"prior kept when server has none":    {prior: types.StringValue("batch"), want: "batch"},
		"import has no prior":                {prior: types.StringNull(), want: "realtime"},
		"empty state from an older provider": {prior: types.StringValue(""), want: "realtime"},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			got := signalMode(&client.Signal{Mode: tc.server}, tc.prior)
			if got.ValueString() != tc.want {
				t.Errorf("signalMode() = %q, want %q", got.ValueString(), tc.want)
			}
		})
	}
}

func TestAccSignalResourceSelfHostedRoute(t *testing.T) {
	_, baseURL := newFakeAPI(t)

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: providerConfig(baseURL) + `
resource "lmnr_llm_profile" "openai" {
  name     = "openai"
  llm_provider = "openai_responses"
  models   = ["gpt-5-mini"]
  api_key  = "sk-test"
}
resource "lmnr_signal" "test" {
  name           = "Routed"
  prompt         = "Identify failures"
  llm_profile_id = lmnr_llm_profile.openai.id
  model          = "gpt-5-mini"
` + signalSchema + `}`,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttrPair("lmnr_signal.test", "llm_profile_id", "lmnr_llm_profile.openai", "id"),
					resource.TestCheckResourceAttr("lmnr_signal.test", "llm_profile_name", "openai"),
					resource.TestCheckResourceAttr("lmnr_signal.test", "model", "gpt-5-mini"),
				),
			},
		},
	})
}

func TestAccSignalResourceValidation(t *testing.T) {
	cases := map[string]struct {
		body string
		err  string
	}{
		"operator not valid for column": {
			body: `filters = [{ column = "status", operator = "gt", value = "error" }]`,
			err:  `Invalid filter operator`,
		},
		"list value for scalar column": {
			body: `filters = [{ column = "total_token_count", operator = "gt", values = ["1"] }]`,
			err:  "Use value",
		},
		"value and values": {
			body: `filters = [{ column = "tags", operator = "includes", value = "a", values = ["a"] }]`,
			err:  "Invalid Attribute Combination",
		},
		"non-numeric token count": {
			body: `filters = [{ column = "total_token_count", operator = "gt", value = "Inf" }]`,
			err:  "must be a finite number",
		},
		"span names without spanName trigger": {
			body: `trigger = { type = "rootSpanFinished", span_names = ["a"] }`,
			err:  "span_names",
		},
		"spanName trigger without span names": {
			body: `trigger = { type = "spanName" }`,
			err:  "span_names",
		},
		"model without profile": {
			body: `model = "gpt-5-mini"`,
			err:  "Invalid Attribute Combination",
		},
		"padded name": {
			body: ``,
			err:  "Invalid whitespace",
		},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			signalName := "Validation"
			if name == "padded name" {
				signalName = " Validation "
			}
			resource.UnitTest(t, resource.TestCase{
				ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
				Steps: []resource.TestStep{{
					PlanOnly: true,
					Config: providerConfig("http://127.0.0.1:1") + fmt.Sprintf(`
resource "lmnr_signal" "test" {
  name   = %q
  prompt = "Identify failures"
  %s
`, signalName, tc.body) + signalSchema + `}`,
					ExpectError: regexp.MustCompile(tc.err),
				}},
			})
		})
	}
}
