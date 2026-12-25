package deploy

import "testing"

func TestDesignChecks(t *testing.T) {
	text := "目标结构 · SQL 变更 #96\n```sql\nCREATE TABLE demo(id bigint);\n```"
	match, state := schemaCheck(text, map[string]string{"change:96": "CREATE TABLE demo(id bigint);"})
	missing, unknown := schemaCheck(text, nil)
	if match != "建表语句与登记 SQL 一致" || state != "passed" || missing != "未找到关联 SQL" || unknown != "unverified" {
		t.Fatal("wrong SQL proof")
	}
	if operationExists([]byte("invalid"), "get /demo") {
		t.Fatal("invalid snapshot")
	}
}
