package gitops

import (
	"testing"
	"time"

	"github.com/ArnoldVanN/argus/apps/server/internal/config"
)

func TestEncodeKeepsFile(t *testing.T) {
	const prev = `# Managed by argus's config editor. Changes are proposed as pull requests.
endpoints:
  # The example.
  - key: git-example
    name: From the repository
    url: https://example.com
    interval: 1m
    conditions: ["[STATUS] == 200"]
  - key: other
    url: https://other.test
    conditions: ["[STATUS] == 200"]
`
	doc, err := Decode([]byte(prev))
	if err != nil {
		t.Fatal(err)
	}
	// What the editor sends: every field, defaults included.
	e := config.Endpoint{
		Key: "git-example", Name: "From the repository", Description: "test", Type: "http",
		URL: "https://example.com", Interval: config.Duration(time.Minute), Timeout: config.Duration(10 * time.Second),
		Method: "GET", Conditions: []string{"[STATUS] == 200"}, FailureThreshold: 1, SuccessThreshold: 1,
		Alerts: []config.Alert{{Target: "ops", FailureThreshold: 3, SuccessThreshold: 5}},
	}
	if err := PutEndpoint(e)(doc); err != nil {
		t.Fatal(err)
	}
	if err := PutEndpoint(config.Endpoint{Key: "new", Name: "new", URL: "https://new.test", Conditions: []string{"[STATUS] == 200"}, Interval: config.Duration(90 * time.Second)})(doc); err != nil {
		t.Fatal(err)
	}
	out, err := doc.Encode([]byte(prev))
	if err != nil {
		t.Fatal(err)
	}
	const want = `# Managed by argus's config editor. Changes are proposed as pull requests.
endpoints:
  # The example.
  - key: git-example
    name: From the repository
    description: test
    url: https://example.com
    interval: 1m
    conditions: ["[STATUS] == 200"]
    alerts:
      - target: ops
        successThreshold: 5
  - key: other
    url: https://other.test
    conditions: ["[STATUS] == 200"]
  - key: new
    url: https://new.test
    interval: 1m30s
    conditions:
      - '[STATUS] == 200'
`
	if string(out) != want {
		t.Errorf("got:\n%s\nwant:\n%s", out, want)
	}
}
