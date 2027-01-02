// Package migrations holds the approved SQL in application order.
package migrations

import _ "embed"

//go:embed family_budget_stage1_001.sql
var initial string

//go:embed family_budget_stage1_002.sql
var safeguards string

// Scripts returns a fresh list. Version numbers start at 1. Each script
// owns its transaction and records its version before committing.
func Scripts() []string {
	return []string{initial, safeguards}
}
