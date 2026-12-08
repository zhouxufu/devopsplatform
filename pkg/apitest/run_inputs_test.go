package apitest

import (
	"reflect"
	"testing"
)

func TestRunInputReferencesKeepProtectedUsesAcrossFields(t *testing.T) {
	request := Request{
		Path:    "/orders?event={{var.event}}&%74oken={{var.querySecret}}",
		Body:    `{"sample":"{{var.sample}}","nested":[{"password":{"raw":"{{var.internal}}"}}],"key":"{{var.mixed}}","other":"{{var.loginValue}}"}`,
		Headers: map[string]string{"Authorization": "Bearer {{var.mixed}}"},
		Form:    []FormField{{Name: "shareToken", Value: "{{step.token}}"}, {Name: "id", Value: "{{var.formSample}}"}},
	}
	auth := Auth{Mode: "login", BodyType: "form", Body: "password=%7B%7Bvar.loginValue%7D%7D"}
	want := map[string]bool{"event": true, "querySecret": false, "sample": true, "internal": false, "mixed": false, "loginValue": false, "formSample": true}
	if got := RunInputReferences(request, auth); !reflect.DeepEqual(got, want) {
		t.Fatal(got)
	}
}
