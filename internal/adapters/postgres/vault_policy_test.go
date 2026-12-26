package postgres

import "testing"

func TestVaultReadPolicy(t *testing.T) {
	for _, path := range []string{"notes/My Doc.md", "main.go", "资料/说明.TXT"} {
		if !ValidVaultRead(path, "Summarize") {
			t.Errorf("text denied: %s", path)
		}
	}
	for _, path := range []string{"", "../root.md", "C:/file.md", "/file.md", "dir\\file.md", "file\x00.md", "notes/.env.json", "credentials.yaml", "dir/secret.txt", ".git/config.md", "image.png"} {
		if ValidVaultRead(path, "Summarize") {
			t.Errorf("invalid file accepted: %s", path)
		}
	}
	for _, prompt := range []string{"", " ", "password=fixture", "api_key: fixture"} {
		if ValidVaultRead("notes/test.md", prompt) {
			t.Error("unsafe or empty prompt accepted")
		}
	}
}
