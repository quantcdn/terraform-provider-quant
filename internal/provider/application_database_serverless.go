package provider

import (
	"fmt"
	"math/big"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/types"
	quantadmingo "github.com/quantcdn/quant-admin-go/v4"
)

// Aurora Serverless support for quant_application_database. A cluster has
// min_acu, max_acu and seconds_until_auto_pause; an RDS instance has
// instance_class, storage_gb and multi_az. The API answers 400 when a resize
// mixes the two, so the provider refuses the other class's fields first.

var (
	rdsOnlyFields        = []string{"instance_class", "storage_gb", "multi_az"}
	serverlessOnlyFields = []string{"min_acu", "max_acu", "seconds_until_auto_pause"}
)

func serverlessSizeOf(db *quantadmingo.ApplicationDatabaseInstance) databaseSize {
	return databaseSize{
		InstanceID:            db.GetInstanceId(),
		Serverless:            true,
		MinAcu:                float64(db.GetMinAcu()),
		MaxAcu:                float64(db.GetMaxAcu()),
		SecondsUntilAutoPause: int64(db.GetSecondsUntilAutoPause()),
	}
}

// wrongClassFields names the configured fields that the database class does
// not have.
func wrongClassFields(data *applicationDatabaseModel, current databaseSize) []string {
	values := map[string]attr.Value{
		"instance_class": data.InstanceClass, "storage_gb": data.StorageGb, "multi_az": data.MultiAz,
		"min_acu": data.MinAcu, "max_acu": data.MaxAcu, "seconds_until_auto_pause": data.SecondsUntilAutoPause,
	}
	names := serverlessOnlyFields
	if current.Serverless {
		names = rdsOnlyFields
	}
	var wrong []string
	for _, name := range names {
		if isKnown(values[name]) {
			wrong = append(wrong, name)
		}
	}
	return wrong
}

func wrongClassText(name string, current databaseSize) string {
	if current.Serverless {
		return fmt.Sprintf("%s applies to an RDS instance only. This application has an Aurora Serverless cluster: set min_acu, max_acu or seconds_until_auto_pause.", name)
	}
	return fmt.Sprintf("%s applies to an Aurora Serverless cluster only. This application has an RDS instance: set instance_class, storage_gb or multi_az.", name)
}

// serverlessResizeBody sets only the ACU fields that are set and differ.
func serverlessResizeBody(data *applicationDatabaseModel, current databaseSize) (quantadmingo.ResizeApplicationDatabaseRequest, bool) {
	body := quantadmingo.ResizeApplicationDatabaseRequest{}
	changed := false
	if v, ok := numberValue(data.MinAcu); ok && v != current.MinAcu {
		body.SetMinAcu(float32(v))
		changed = true
	}
	if v, ok := numberValue(data.MaxAcu); ok && v != current.MaxAcu {
		body.SetMaxAcu(float32(v))
		changed = true
	}
	if isKnown(data.SecondsUntilAutoPause) && data.SecondsUntilAutoPause.ValueInt64() != current.SecondsUntilAutoPause {
		body.SetSecondsUntilAutoPause(int32(data.SecondsUntilAutoPause.ValueInt64()))
		changed = true
	}
	return body, changed
}

func fillPlannedServerless(data *applicationDatabaseModel, current databaseSize) {
	data.InstanceClass, data.StorageGb, data.MultiAz = types.StringNull(), types.Int64Null(), types.BoolNull()
	if !isKnown(data.MinAcu) {
		data.MinAcu = acuValue(current.MinAcu)
	}
	if !isKnown(data.MaxAcu) {
		data.MaxAcu = acuValue(current.MaxAcu)
	}
	if !isKnown(data.SecondsUntilAutoPause) {
		data.SecondsUntilAutoPause = types.Int64Value(current.SecondsUntilAutoPause)
	}
}

func setServerlessSize(data *applicationDatabaseModel, current databaseSize) {
	data.InstanceClass, data.StorageGb, data.MultiAz = types.StringNull(), types.Int64Null(), types.BoolNull()
	data.MinAcu = acuValue(current.MinAcu)
	data.MaxAcu = acuValue(current.MaxAcu)
	data.SecondsUntilAutoPause = types.Int64Value(current.SecondsUntilAutoPause)
}

func acuValue(v float64) types.Number {
	return types.NumberValue(big.NewFloat(v))
}

func numberValue(v types.Number) (float64, bool) {
	if !isKnown(v) {
		return 0, false
	}
	f, _ := v.ValueBigFloat().Float64()
	return f, true
}
