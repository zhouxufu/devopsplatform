package deploy

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
)

func TestEnvironmentOAuthClientReuseAndIsolation(t *testing.T) {
	st, h := scenarioFixture(t)
	c := crossCase()
	const key = "zfbDevOAuthClient"
	for i := range c.Steps {
		c.Steps[i].Request.Body = `{"client_id":"{{var.zfbDevOAuthClientId}}","client_secret":"{{var.zfbDevOAuthClientSecret}}"}`
	}
	c = saveScenario(t, h, c)
	url := fmt.Sprintf("/api/api-testing/scenario-cases/%d/bindings", c.ID)
	input := func(service string, rev int64, values map[string]string) scenarioBindingInput {
		sel := scenarioInput(t, st, c, "scope", "test").Targets[service]
		return scenarioBindingInput{Service: service, Environment: "test", ClientKey: key, ClientRevision: rev, CaseRevision: c.Revision, TargetKey: sel.Key, Fingerprint: sel.Fingerprint, VariablesDigest: sel.VariablesDigest, Values: values}
	}
	save := func(in scenarioBindingInput, want int) {
		t.Helper()
		w := apiTestingRequest(h, "POST", url, "alice", "admin", in)
		if w.Code != want {
			t.Fatalf("%d %s", w.Code, w.Body.String())
		}
	}
	vars := func(service, env string) map[string]string {
		t.Helper()
		v, err := st.apiTestVariables(st.GetService(service), st.GetServiceEnvironment(service, env))
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	pair := map[string]string{key + "Id": "client-one", key + "Secret": "hidden-one"}
	first := input("orders", 0, pair)
	if w := apiTestingRequest(h, "POST", url, "alice", "member", first); w.Code != 403 {
		t.Fatal(w.Code)
	}
	save(first, 200)
	save(first, 409)
	if vars("orders", "test")[key+"Secret"] != "hidden-one" || vars("other", "test")[key+"Secret"] != "" || vars("orders", "prod")[key+"Secret"] != "" {
		t.Fatal("credential scope mismatch")
	}
	ctx, err := st.scenarioContext(&c, "test")
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := json.Marshal(ctx)
	if strings.Contains(string(raw), "hidden-one") {
		t.Fatal("context disclosed stored credential")
	}
	save(input("other", 1, nil), 200)
	if vars("other", "test")[key+"Id"] != "client-one" {
		t.Fatal("reuse failed")
	}
	pair[key+"Secret"] = "hidden-two"
	save(input("orders", 1, pair), 200)
	if vars("other", "test")[key+"Secret"] != "hidden-two" {
		t.Fatal("rotation did not reach linked application")
	}
	env := st.GetServiceEnvironment("orders", "test")
	old, err := st.decryptRuntimeEnvironment(env.runtimeEnvEncrypted)
	if err != nil || old[key+"Id"] != "" || old["API_PASSWORD"] == "" {
		t.Fatal("deployment variables changed")
	}
}
