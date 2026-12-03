---
page_title: "Quant: quant_application_database"
subcategory: "Quant Cloud"
description: |-
  Manages the size of a Quant Cloud application's active database: instance class, storage and Multi-AZ.
---

# Application Database Resource

Manages the size of a Quant Cloud application's active database: the instance class, the allocated storage and Multi-AZ. The application must already have a database.

Create adopts the database the application has. Destroy removes the resource from the state only: the database is never deleted. To add a new database, promote it or delete one, use the dashboard or the API.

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
resource "quant_application" "example" {
  app_name = "example-app"
  # ...
  database = {
    engine = "postgres"
  }
}

resource "quant_application_database" "example" {
  application    = quant_application.example.app_name
  instance_class = "db.t4g.small"
  storage_gb     = 40
  multi_az       = true
}
```

## Argument Reference

### Required

* `application` (String) - (Required) The application name. A change replaces the resource.

### Optional

* `instance_class` (String) - (Optional) Valid values: `db.t4g.micro`, `db.t4g.small`, `db.t4g.medium`, `db.t4g.large`, `db.t4g.xlarge`, `db.t4g.2xlarge`. If not set, the current class is kept.
* `storage_gb` (Number) - (Optional) Allocated storage in GiB, 20 to 900. Storage grows only, by at least 10 % (rounded up). Storage autoscaling is on, up to 1000. If not set, the current allocation is kept.
* `multi_az` (Boolean) - (Optional) Whether the database has a standby in a second availability zone. If not set, the current value is kept.
* `apply_immediately` (Boolean) - (Optional) `true` (default): resize now. `false`: resize in the next maintenance window. The platform does not store this value.
* `organisation` (String) - (Optional) The organisation machine name. Defaults to the provider organisation. A change replaces the resource.

## Attribute Reference

In addition to all arguments above, the following attributes are exported:

* `instance_id` (String) - (Read-Only) The active database instance. It changes when a new database is promoted.

## Notes

* The plan fails if `storage_gb` is smaller than the current value, or grows by less than 10 %. For example, from 20 GB the next value is at least 22 GB.
* A resize that RDS has accepted but not applied yet counts as the current size. With `apply_immediately = false`, the plan after apply is empty, although the database keeps its old size until the maintenance window.
* To withdraw a change that waits for the maintenance window, set the attribute back to the live value.
* A resize with `apply_immediately = true` changes the database now. A change of instance class restarts the database, so it has a short outage. A Multi-AZ change does not restart it, but performance can drop while RDS creates the standby.
* The provider sends only the attributes that differ from the current size.
* When a new database is promoted, the resource follows the new active instance. The next plan shows any difference between its size and the configuration.
* If another change holds the application's database lock (a provision, promote or delete), the apply fails with a 409 and the platform message. Wait until the change is complete, then apply again.
* If the application has no database, create fails.

## Import

Import with `organisation/application`, or with `application` for the provider organisation. The import fails if the application has no active database.

```bash
terraform import quant_application_database.example example-org/example-app
```

With Pulumi:

```bash
pulumi import quant:index:ApplicationDatabase example example-org/example-app
```
