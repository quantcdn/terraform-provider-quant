---
page_title: "Quant: quant_rule_serve_static"
subcategory: "Rules"
description: |-
  Manages a Quant serve static rule. The rule serves a static file from the project for matching requests.
---

# Rule Serve Static Resource

Manages a Quant serve static rule. The rule serves a static file from the project for matching requests.

## Example Usage

```hcl
provider "quant" {
  bearer       = var.quant_api_token
  organization = "example-org"
  # AU Government customers: uncomment to use the QuantGov dashboard.
  # base_url   = "https://dash.quantgov.cloud"
}
```

```hcl
resource "quant_rule_serve_static" "example" {
  name             = "maintenance-page"
  project          = "example-project"
  domain           = ["any"]
  url              = ["/maintenance*"]
  static_file_path = "/maintenance.html"
}
```

## Argument Reference

### Required

* `domain` (List of String) - (Required) Domain patterns (default: any).
* `static_file_path` (String) - (Required) Path to the static file to serve.
* `url` (List of String) - (Required) URL patterns.

### Optional

#### Rule Selection Criteria

* `asn` (String) - (Optional) ASN filter type (asn_is, asn_is_not, any).
* `asn_is` (List of String) - (Optional) Allowed AS numbers.
* `asn_is_not` (List of String) - (Optional) Excluded AS numbers.
* `country` (String) - (Optional) Country filter type (country_is, country_is_not, any).
* `country_is` (List of String) - (Optional) Allowed countries.
* `country_is_not` (List of String) - (Optional) Excluded countries.
* `disabled` (Boolean) - (Optional) Whether rule is disabled. Defaults to `false`.
* `ip` (String) - (Optional) IP filter type (ip_is, ip_is_not, any).
* `ip_is` (List of String) - (Optional) Allowed IP addresses.
* `ip_is_not` (List of String) - (Optional) Excluded IP addresses.
* `method` (String) - (Optional) Method filter type (method_is, method_is_not, any).
* `method_is` (List of String) - (Optional) Allowed HTTP methods.
* `method_is_not` (List of String) - (Optional) Excluded HTTP methods.
* `name` (String) - (Optional, Computed) Rule name. Computed from the API when omitted; always set it explicitly.
* `organization` (String) - (Optional) Organization identifier.
* `project` (String) - (Optional, Computed) Project identifier. Computed from the API when omitted; always set it explicitly.
* `weight` (Number) - (Optional) Rule weight. Defaults to `0`.

### Schedule

* `schedule` (Attributes) - (Optional) When the rule applies. Without a schedule the rule always applies. Removing the block clears the schedule. While rule schedules are not enabled on the platform, the API rejects a schedule with a 422.
  * `timezone` (String) - (Required) IANA time zone, for example `Australia/Melbourne`.
  * `mode` (String) - (Required) `active_during`: the rule applies only inside the windows. `inactive_during`: the rule applies only outside them.
  * `weekly` (Attributes List) - (Optional) Up to 50 weekly windows in local wall time.
    * `days` (List of String) - (Required) Lower-case day names: `sun`, `mon`, `tue`, `wed`, `thu`, `fri`, `sat`.
    * `start` (String) - (Required) `HH:MM`, inclusive.
    * `end` (String) - (Required) `HH:MM` or `24:00`, exclusive. An end that is not later than the start crosses midnight. Equal start and end is a 24-hour window.
  * `once` (Attributes List) - (Optional) Up to 50 one-off ranges in local wall time.
    * `start` (String) - (Required) `YYYY-MM-DDTHH:MM`, inclusive.
    * `end` (String) - (Required) `YYYY-MM-DDTHH:MM`, exclusive.

A schedule with no windows is the same as no schedule: the rule always applies.

```hcl
  schedule = {
    timezone = "Australia/Melbourne"
    mode     = "active_during"
    weekly = [
      { days = ["mon", "tue", "wed", "thu", "fri"], start = "09:00", end = "17:00" }
    ]
  }
```

## Attribute Reference

In addition to all arguments above, the following attributes are exported:

* `action` (String) - (Read-Only) Rule action.
* `action_config` (Object) - (Read-Only) Action configuration as returned by the API.
* `only_with_cookie` (String) - (Read-Only) Only apply with cookie.
* `rule` (String) - (Read-Only) Rule identifier.
* `rule_id` (String) - (Read-Only) Rule ID.
* `uuid` (String) - (Read-Only) Rule UUID.

## Import

Rules can be imported with the ID `project_machine_name/rule_uuid`. The UUID must be a valid UUID.

```bash
terraform import quant_rule_serve_static.example "example-project/12345678-1234-1234-1234-123456789abc"
```
