package config

import (
	"os"
	"regexp"
	"strings"
)

// secretRef matches ${secret:NAME}, with any NAME so a malformed one is
// reported rather than left as text.
var secretRef = regexp.MustCompile(`\$\{secret:([^}]*)\}`)

var secretName = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

// SecretNamePattern is the rule secret names follow.
const SecretNamePattern = "[A-Za-z_][A-Za-z0-9_]*"

func ValidSecretName(name string) bool { return secretName.MatchString(name) }

// SecretRef is how config references the secret name.
func SecretRef(name string) string { return "${secret:" + name + "}" }

// HasSecretRef reports whether s references a secret as ${secret:NAME}.
func HasSecretRef(s string) bool { return secretRef.MatchString(s) }

// SecretRefs returns the names s references, in order, with repeats.
func SecretRefs(s string) []string {
	var names []string
	for _, m := range secretRef.FindAllStringSubmatch(s, -1) {
		names = append(names, m[1])
	}
	return names
}

// ReplaceSecretRefs replaces each ${secret:NAME} in s with value(NAME).
func ReplaceSecretRefs(s string, value func(name string) string) string {
	return secretRef.ReplaceAllStringFunc(s, func(m string) string {
		return value(secretRef.FindStringSubmatch(m)[1])
	})
}

// expandEnv expands ${VAR} and $VAR from the environment, keeping
// ${secret:NAME} for the secrets store to resolve when the value is used.
func expandEnv(s string) string {
	return os.Expand(s, func(name string) string {
		if strings.HasPrefix(name, "secret:") {
			return "${" + name + "}"
		}
		return os.Getenv(name)
	})
}
