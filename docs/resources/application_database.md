---
page_title: "Quant: quant_application_database"
subcategory: "Quant Cloud"
description: |-
  Manages the size of a Quant Cloud application's active database: instance class, storage and Multi-AZ for an RDS instance, or the ACU range for an Aurora Serverless cluster.
---

# Application Database Resource

Manages the size of a Quant Cloud application's active database. The application must already have a database. An RDS instance is sized by the instance class, the allocated storage and Multi-AZ. An Aurora Serverless cluster (`class = "aurora-serverless"` on the application's `database`) is sized by `min_acu`, `max_acu` and `seconds_until_auto_pause`.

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

An Aurora Serverless cluster:

```hcl
resource "quant_application" "serverless" {
  app_name = "example-serverless"
  # ...
  database = {
    engine  = "postgres"
    class   = "aurora-serverless"
    max_acu = 4
  }
}

resource "quant_application_database" "serverless" {
  application              = quant_application.serverless.app_name
  min_acu                  = 0
  max_acu                  = 8
  seconds_until_auto_pause = 900
}
```

## Argument Reference

### Required

* `application` (String) - (Required) The application name. A change replaces the resource.

### Optional

* `instance_class` (String) - (Optional) RDS instance only. Valid values: `db.t4g.micro`, `db.t4g.small`, `db.t4g.medium`, `db.t4g.large`, `db.t4g.xlarge`, `db.t4g.2xlarge`. If not set, the current class is kept.
* `storage_gb` (Number) - (Optional) RDS instance only. Allocated storage in GiB, 20 to 900. Storage grows only, by at least 10 % (rounded up). Storage autoscaling is on, up to 1000. If not set, the current allocation is kept.
* `multi_az` (Boolean) - (Optional) RDS instance only. Whether the database has a standby in a second availability zone. If not set, the current value is kept.
* `min_acu` (Number) - (Optional) Aurora Serverless only. The capacity floor in ACUs, 0 to 16 in steps of 0.5. `0` lets the cluster pause when it is idle. If not set, the current value is kept.
* `max_acu` (Number) - (Optional) Aurora Serverless only. The capacity ceiling in ACUs, 1 to 16 in steps of 0.5. If not set, the current value is kept.
* `seconds_until_auto_pause` (Number) - (Optional) Aurora Serverless only. The idle time in seconds, 300 to 86400, before a cluster with `min_acu = 0` pauses. If not set, the current value is kept.
* `apply_immediately` (Boolean) - (Optional) `true` (default): resize now. `false`: resize in the next maintenance window. The platform does not store this value. An Aurora Serverless cluster always resizes now.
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
* The attributes of the other database class stay null. Set one of them and the plan fails (on create, the apply fails before any change), because the API refuses a resize that mixes the two classes.
* The first connection to a paused cluster takes some seconds. The application must retry it.

## Import

Import with `organisation/application`, or with `application` for the provider organisation. The import fails if the application has no active database.

```bash
terraform import quant_application_database.example example-org/example-app
```

With Pulumi:

```bash
pulumi import quant:index:ApplicationDatabase example example-org/example-app
```
