// Isolated release fixture. Deployment updates a live HTTP document root.
package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"
)

func must(err error) {
	if err != nil {
		panic(err)
	}
}
func digest(b []byte) string { return fmt.Sprintf("sha256:%x", sha256.Sum256(b)) }
func main() {
	exe, err := os.Executable()
	must(err)
	root := filepath.Dir(exe)
	if os.Getenv("WUMODE_RELEASE_DATABASE") != "" || os.Args[5] != "loopback" {
		os.Exit(1)
	}
	read := func(name string) []byte { b, e := os.ReadFile(filepath.Join(root, name)); must(e); return b }
	write := func(name string, b []byte) { must(os.WriteFile(filepath.Join(root, name), b, 0600)) }
	flag := func(name string) bool { _, err := os.Stat(filepath.Join(root, name)); return err == nil }
	phase, sha := os.Args[1], os.Args[2]
	out := map[string]any{}
	switch phase {
	case "preflight", "probe":
		if phase == "probe" && flag("disconnect") {
			os.Exit(1)
		}
		if !flag("site/live") {
			out["Empty"] = true
			break
		}
		client := http.Client{Timeout: 2 * time.Second}
		response, err := client.Get(string(read("endpoint")) + "/live")
		must(err)
		defer response.Body.Close()
		b, err := io.ReadAll(response.Body)
		must(err)
		out["Healthy"] = response.StatusCode == 200
		out["SHA"] = strings.SplitN(string(b), "\n", 2)[0]
		out["Digest"] = digest(b)
		out["Resource"] = bytes.Contains(b, []byte("<title>Release"))
		out["Persisted"] = string(read("active")) == digest(b)
	case "build":
		source, err := os.ReadFile("title")
		must(err)
		b := []byte(sha + "\n<title>" + string(source) + "</title>")
		write("artifact", b)
		out["Digest"] = digest(b)
	case "test":
		if !bytes.Contains(read("artifact"), []byte("<title>Release")) {
			os.Exit(1)
		}
	case "backup":
		if flag("site/live") {
			write("backup", read("site/live"))
			if !bytes.Equal(read("backup"), read("site/live")) {
				os.Exit(1)
			}
		}
	case "transfer":
		if digest(read("artifact")) != os.Args[4] {
			os.Exit(1)
		}
		write("candidate", read("artifact"))
	case "activate":
		if flag("activated-" + sha) {
			os.Exit(2)
		}
		write("activated-"+sha, []byte("once"))
		write("site/live", read("candidate"))
		write("active", []byte(digest(read("candidate"))))
		if flag("rollback") {
			write("site/live", read("backup"))
			write("active", []byte(digest(read("backup"))))
			os.Exit(1)
		}
	default:
		os.Exit(1)
	}
	must(json.NewEncoder(os.Stdout).Encode(out))
}
