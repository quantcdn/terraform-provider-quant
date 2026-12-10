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
