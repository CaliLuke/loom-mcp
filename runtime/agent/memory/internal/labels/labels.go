// Package labels implements the common memory filter predicate.
package labels

// Match requires each requested key to be present with the exact value.
func Match(values, query map[string]string) bool {
	for key, want := range query {
		if got, ok := values[key]; !ok || got != want {
			return false
		}
	}
	return true
}
