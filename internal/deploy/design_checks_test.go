package deploy

import "testing"

func TestDesignChecks(t *testing.T) {
	text := "目标结构 · SQL 变更 #96\n```sql\nCREATE TABLE demo(id bigint);\n```"
	if checkSchema(text, map[string]string{"change:96": "CREATE TABLE demo(id bigint);"}) != "建表语句与登记 SQL 一致" || checkSchema(text, nil) != "未找到关联 SQL" {
		t.Fatal("wrong SQL proof")
	}
	if operationExists([]byte("invalid"), "get /demo") {
		t.Fatal("invalid snapshot")
	}
}
