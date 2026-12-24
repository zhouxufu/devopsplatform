package deploy

import "testing"

func TestDesignInspectionType(t *testing.T) {
	for _, pair := range [][2]string{{"BIGINT", "bigint(20)"}, {"tinyint(2) unsigned", "tinyint unsigned"}, {"int(10)", "int(11)"}} {
		if !sameInspectionType(pair[0], pair[1]) {
			t.Fatal(pair)
		}
	}
	for _, pair := range [][2]string{{"int", "int(10) unsigned"}, {"int", "bigint(20)"}, {"decimal(8,2)", "decimal(8,3)"}, {"varchar(64)", "varchar(128)"}, {"datetime(3)", "datetime"}, {"int(4) zerofill", "int(8) zerofill"}} {
		if sameInspectionType(pair[0], pair[1]) {
			t.Fatal(pair)
		}
	}
}
