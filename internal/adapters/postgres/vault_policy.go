package postgres

import (
	"io/fs"
	"path"
	"regexp"
	"strings"
)

// These are the installed Vault product's supported text types. The device
// still authorizes the actual directory, file identity, size and contents.
var vaultText = regexp.MustCompile(`(?i)\.(md|txt|py|js|ts|tsx|jsx|go|rs|css|html|csv|json|yaml|yml|toml)$`)
var vaultBlocked = regexp.MustCompile(`(?i)credential|password|passwd|secret|token|keychain|private|id_rsa|id_ed25519|^(env|config|auth|cookies?)$`)
var vaultSensitive = regexp.MustCompile(`(?i)-----BEGIN [^-]*PRIVATE KEY|(?:password|passwd|token|api[_-]?key|secret)["']?\s*[:=]\s*\S|\b(?:ghp_|github_pat_|sk-|wu2_)[\w-]{12,}`)

func ValidVaultRead(file, prompt string) bool {
	if !fs.ValidPath(file) || !vaultText.MatchString(file) || strings.ContainsAny(file, "\\:\x00\r\n~") || len(file) > 240 || strings.TrimSpace(prompt) == "" || len(prompt) > 2000 || vaultSensitive.MatchString(prompt) {
		return false
	}
	for _, part := range strings.Split(file, "/") {
		if strings.HasPrefix(part, ".") || strings.HasSuffix(part, ".") || strings.HasSuffix(part, " ") || vaultBlocked.MatchString(strings.TrimSuffix(part, path.Ext(part))) {
			return false
		}
	}
	return true
}

type VaultProblem string

func (v VaultProblem) Error() string { return string(v) }
