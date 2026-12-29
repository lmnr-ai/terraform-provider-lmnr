## 0.1.1 (December 29, 2026)

BUG FIXES:

* resource/lmnr_signal: Fix `Provider produced inconsistent result after apply` on `mode`, which Laminar no longer returns, and on a `structured_output` with `additionalProperties = false` or an empty description

DEPRECATIONS:

* resource/lmnr_signal, data-source/lmnr_signal: `mode` is deprecated. Laminar no longer has a processing mode and ignores it

## 0.1.0 (September 28, 2026)

FEATURES:

* **New Resource:** `lmnr_signal`
* **New Resource:** `lmnr_llm_profile`
* **New Data Source:** `lmnr_signal`
* **New Data Source:** `lmnr_llm_profile`
* **New Data Source:** `lmnr_project`
