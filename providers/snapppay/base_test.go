package snapppay

import "testing"

func TestStageIsolation(t *testing.T) {
	const prod = "https://prod.example"
	for _, s := range []string{"", prod, ProductionURL, "https://API.SNAPPPAY.IR.:443/api/online/", "https://prod.example:0443", "http://stage.example", "https://bad@stage.example", "https://stage.example:99999", "https://stage.example?", "https://stage.example#", "https://prod.example/api%2fonline"} {
		if Base(prod, s, true) != "" {
			t.Errorf("accepted %q", s)
		}
	}
	if Base(prod, "https://STAGE.example:443", true) != "https://stage.example/api/online/" || Base(prod, "", false) != prod+"/api/online/" || Base("", "", false) != "" {
		t.Fatal("environment selection")
	}
}
