package recovery_test

import (
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"image/png"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/zxy920319/WuMode-Hub/internal/adapters/legacy"
	"github.com/zxy920319/WuMode-Hub/internal/adapters/memory"
	"github.com/zxy920319/WuMode-Hub/internal/adapters/private"
	"github.com/zxy920319/WuMode-Hub/internal/core/authority"
	"github.com/zxy920319/WuMode-Hub/internal/core/recovery"
	"github.com/zxy920319/WuMode-Hub/internal/core/requirements"
)

const key = "338e78c6-40ea-4fc6-9d0d-b867850cd074"
const project = "c1d71897-8b4f-4b08-bec8-62b323bd3f35"
const hash = "3d11e15833319a642b06769de76c8607751d0531ef85a1833a085b9dbf6a36c0"
const imageHash = "fd5520929f0108faf618ba5bda33b703935b59ea596f571ce59146faf86b9c0f"

func fixture(t *testing.T, name string) []byte {
	t.Helper()
	b, err := os.ReadFile("../../../api/compat/" + name + ".json")
	check(t, err, nil)
	return b
}
func check(t *testing.T, err, want error) {
	t.Helper()
	if !errors.Is(err, want) {
		t.Fatalf("got %v, want %v", err, want)
	}
}
func access(role authority.Role) recovery.Access {
	now := time.Unix(1760000000, 0)
	id := authority.Identity{ActorID: string(role), WorkspaceID: "workspace", Role: role, ExpiresAt: now.Add(time.Hour)}
	if role == authority.Agent {
		id.SessionID = "session"
		id.ProjectScopes = map[string]map[authority.Scope]bool{project: {authority.Read: true, authority.PlanWrite: true}}
	}
	return recovery.Access{Workspace: "workspace", Now: func() time.Time { return now }, Current: func() authority.Identity { return id }}
}
func decode(media string, b []byte) (recovery.Dimensions, error) {
	image, err := png.Decode(bytes.NewReader(b))
	if err != nil || media != "image/png" {
		return recovery.Dimensions{}, recovery.ErrInvalid
	}
	return recovery.Dimensions{Width: image.Bounds().Dx(), Height: image.Bounds().Dy(), Frames: 1}, nil
}

func TestOwnerAttachmentsAndScopedReferences(t *testing.T) {
	var doc struct {
		Payload struct {
			Blobs []struct {
				Content string `json:"content_base64"`
			} `json:"attachment_blobs"`
		}
	}
	check(t, json.Unmarshal(fixture(t, "recovery"), &doc), nil)
	data, err := base64.StdEncoding.DecodeString(doc.Payload.Blobs[0].Content)
	check(t, err, nil)
	owner, agent := access(authority.Owner), access(authority.Agent)
	s := recovery.NewAssets(owner.Workspace, project, decode)
	_, err = s.Upload(agent, "id", key, "image/png", data, false)
	check(t, err, recovery.ErrDenied)
	_, err = s.Upload(owner, "id", key, "image/png", data, true)
	check(t, err, requirements.ErrArchived)
	_, err = s.Upload(owner, "id", key, "image/jpeg", data, false)
	check(t, err, recovery.ErrInvalid)
	m, err := s.Upload(owner, "id", key, "image/png", data, false)
	check(t, err, nil)
	if m.SHA256 != imageHash || m.ByteLength != 95 || m.Width != 3 || m.Height != 2 {
		t.Fatal(m)
	}
	replay, err := s.Upload(owner, "retry", key, "image/png", data, false)
	check(t, err, nil)
	if replay != m {
		t.Fatal("replay changed result")
	}
	_, err = s.Upload(owner, "retry", key, "image/png", append(data, 0), false)
	check(t, err, recovery.ErrConflict)
	data[0] = 0
	_, _, err = s.Read(agent, m.ID, m.ETag)
	check(t, err, recovery.ErrDenied)
	_, body, err := s.Read(owner, m.ID, "W/"+m.ETag)
	check(t, err, nil)
	if body != nil {
		t.Fatal("conditional body")
	}
	_, body, err = s.Read(owner, m.ID, "")
	check(t, err, nil)
	body[0] = 0
	_, body, err = s.Read(owner, m.ID, "")
	check(t, err, nil)
	if body[0] != 137 {
		t.Fatal("mutable image")
	}
	p := requirements.NewProject(project, "", nil)
	ref := requirements.Reference{ID: "reference", Kind: requirements.Image, AttachmentID: m.ID, Title: "Photo", Locator: "local", Language: "en", Provenance: "owner", AccessCondition: "private"}
	saved, err := s.SaveReference(agent, p, ref, 0, nil)
	check(t, err, nil)
	if saved.Availability != "available" {
		t.Fatal(saved)
	}
	stored, err := s.Reference(agent, p, ref.ID)
	if stored.Availability != "available" {
		t.Fatal(stored)
	}
	check(t, err, nil)
	other := recovery.NewAssets(owner.Workspace, "other", decode)
	_, err = other.SaveReference(owner, requirements.NewProject("other", "", nil), ref, 0, nil)
	check(t, err, requirements.ErrNotFound)
	_, err = other.Reference(agent, p, ref.ID)
	check(t, err, recovery.ErrDenied)
	grant := recovery.Directory{ProjectID: project, SessionID: "another", Inspect: func(path string) (recovery.Observation, error) { return recovery.Observation{}, nil }}
	lookup := func(id string) (recovery.Directory, bool) { return grant, id == "grant" }
	ref.DirectoryGrantID = "grant"
	ref.RelativePath = "photo.png"
	_, err = s.SaveReference(agent, p, ref, 1, lookup)
	check(t, err, recovery.ErrInvalid)
	ref.AttachmentID = ""
	grant.ProjectID = "different"
	_, err = s.SaveReference(owner, p, ref, 1, lookup)
	check(t, err, recovery.ErrDenied)
	grant.ProjectID = project
	_, err = s.SaveReference(agent, p, ref, 1, lookup)
	check(t, err, recovery.ErrDenied)
	grant.SessionID = "session"
	for _, path := range []string{"../outside", "..\\outside", "C:/other", "/other", "file:stream"} {
		ref.RelativePath = path
		_, err = s.SaveReference(agent, p, ref, 1, lookup)
		check(t, err, recovery.ErrInvalid)
	}
	ref.RelativePath = "photo.png"
	saved, err = s.SaveReference(agent, p, ref, 1, lookup)
	check(t, err, nil)
	if saved.Availability != "missing" || saved.CheckedAt == nil || saved.SourceByteLength != nil || saved.SourceModifiedAt != nil {
		t.Fatal(saved)
	}
	dir := t.TempDir()
	check(t, os.WriteFile(filepath.Join(dir, "photo.png"), body, 0600), nil)
	root, err := os.OpenRoot(dir)
	check(t, err, nil)
	defer root.Close()
	grant.Inspect = private.Inspect(root)
	calls := 0
	revoke := func(id string) (recovery.Directory, bool) { calls++; return grant, calls == 1 }
	_, err = s.SaveReference(agent, p, ref, 2, revoke)
	check(t, err, recovery.ErrDenied)
	saved, err = s.SaveReference(agent, p, ref, 2, lookup)
	check(t, err, nil)
	if saved.Availability != "available" {
		t.Fatal(saved)
	}
	if saved.CheckedAt == nil || saved.SourceByteLength == nil || *saved.SourceByteLength != 95 || saved.SourceModifiedAt == nil {
		t.Fatal(saved)
	}
	*saved.SourceByteLength = 0
	got, err := s.Reference(agent, p, ref.ID)
	check(t, err, nil)
	if *got.SourceByteLength != 95 {
		t.Fatal("mutable observation")
	}
	_, err = p.SaveReference(ref, 3)
	check(t, err, requirements.ErrInvalid)
}

func TestDesktopRestart(t *testing.T) {
	root := t.TempDir()
	name := filepath.Join(root, "drafts.json")
	raw := fixture(t, "private-drafts")
	check(t, os.WriteFile(name, raw, 0600), nil)
	owner := access(authority.Owner)
	store := private.DraftFile{Directory: root}
	old, err := store.Load(owner)
	check(t, err, nil)
	if len(old) != 2 {
		t.Fatal(len(old))
	}
	_, err = store.Load(access(authority.Agent))
	check(t, err, recovery.ErrDenied)
	other := owner
	other.Current = func() authority.Identity { id := owner.Current(); id.ActorID = "other"; return id }
	check(t, store.Set(other, "acb:draft:v1:new-project", nil), recovery.ErrDenied)
	for k, v := range old {
		if strings.Contains(k, "recovery-state") {
			bad := strings.TrimSuffix(v, "}") + ",\"body\":\"not allowed\"}"
			check(t, store.Set(owner, k, &bad), recovery.ErrInvalid)
		}
	}
	after, err := os.ReadFile(name)
	check(t, err, nil)
	if !bytes.Equal(raw, after) {
		t.Fatal("failed write replaced owner file")
	}
	extra := "{\"values\":{}}"
	check(t, store.Set(owner, "acb:draft:v1:new-project", &extra), nil)
	reopened := private.DraftFile{Directory: root}
	again, err := reopened.Load(owner)
	check(t, err, nil)
	for k, v := range old {
		if again[k] != v {
			t.Fatal("changed pending command")
		}
	}
	check(t, reopened.Set(owner, "acb:draft:v1:new-project", nil), nil)
	for _, bad := range []string{`{"owner":"other","owner":"owner","drafts":{}}`, `{"owner":"owner","drafts":{"bad":"{}"}}`, `{"owner":"owner","drafts":{"acb:draft:v1:new-project":"\ud800"}}`} {
		_, err = recovery.RestoreDrafts(owner, []byte(bad))
		check(t, err, recovery.ErrInvalid)
	}
	_, err = recovery.RestoreDrafts(owner, make([]byte, recovery.DraftLimit+1))
	check(t, err, recovery.ErrLimit)
}

// A pinned digest lets the Go-only suite exercise the transfer contract
// without bringing Node or a native codec into the Core build.
type pinned struct{}

func (p pinned) Validate(raw []byte) error {
	if fmt.Sprintf("%x", sha256.Sum256(raw)) != hash {
		return recovery.ErrInvalid
	}
	return nil
}
func (p pinned) Markdown([]byte) ([]byte, error) { return nil, recovery.ErrInvalid }

func TestBundle(t *testing.T) {
	raw := fixture(t, "recovery")
	var doc struct{ Payload json.RawMessage }
	check(t, json.Unmarshal(raw, &doc), nil)
	source := func(workspace, id string) ([]byte, error) { return doc.Payload, nil }
	owner, agent := access(authority.Owner), access(authority.Agent)
	target := memory.NewRestoreTarget("workspace", "owner")
	tr := recovery.Transfer{Decode: decode}
	tr.Graph = pinned{}
	_, _, err := tr.Export(agent, "", false, source)
	check(t, err, recovery.ErrDenied)
	_, _, err = tr.Export(owner, "another", false, source)
	check(t, err, recovery.ErrDenied)
	_, err = tr.Preview(agent, target, key, raw)
	check(t, err, recovery.ErrDenied)
	_, err = tr.Apply(agent, target, key, hash, raw)
	check(t, err, recovery.ErrDenied)
	out, tag, err := tr.Export(owner, project, false, source)
	check(t, err, nil)
	if tag != "\"export-"+hash+"\"" {
		t.Fatal(tag)
	}
	revoked := owner
	calls := 0
	revoked.Current = func() authority.Identity { calls++; id := owner.Current(); id.Revoked = calls > 1; return id }
	_, err = tr.Apply(revoked, target, key, hash, raw)
	check(t, err, recovery.ErrDenied)
	p, err := tr.Preview(owner, target, key, out)
	check(t, err, nil)
	alternate := bytes.Replace(raw, []byte(`"schema_version": 2`), []byte(`"schema_version": 2.0`), 1)
	alternate = bytes.Replace(alternate, []byte(`"byte_length": 95`), []byte(`"byte_length": 9.5e1`), 1)
	if bytes.Equal(alternate, raw) {
		t.Fatal("numeric fixture unchanged")
	}
	normalized, err := tr.Preview(owner, target, key, alternate)
	check(t, err, nil)
	if !reflect.DeepEqual(normalized, p) {
		t.Fatal(normalized)
	}
	if !p.CanApply || p.Hash != hash || p.Objects != 15 {
		t.Fatal(p)
	}
	_, err = tr.Preview(owner, target, "invalid", raw)
	check(t, err, recovery.ErrInvalid)
	_, err = tr.Preview(owner, target, key, bytes.Replace(raw, []byte(imageHash), []byte(strings.Repeat("0", 64)), 1))
	check(t, err, recovery.ErrChecksum)
	_, err = tr.Apply(owner, target, key, "wrong", raw)
	check(t, err, recovery.ErrChecksum)
	r, err := tr.Apply(owner, target, key, hash, raw)
	check(t, err, nil)
	if r.Restored != 15 || r.ID == "" {
		t.Fatal(r)
	}
	if len(p.Warnings) != 2 || p.SchemaVersion != 2 || r.SchemaVersion != 2 {
		t.Fatal(p, r)
	}
	draftKey := "acb:draft:v1:recovery-state:" + key + ":" + key
	drafts, err := recovery.RestoreDrafts(owner, fixture(t, "private-drafts"))
	check(t, err, nil)
	var draft map[string]any
	check(t, json.Unmarshal([]byte(drafts[draftKey]), &draft), nil)
	draft["phase"], draft["preview"], draft["report"] = "applied", p, r
	op := draft["operation"].(map[string]any)
	op["preview_hash"] = p.Hash
	op["descriptor"].(map[string]any)["bundle_hash"] = p.Hash
	wire, err := json.Marshal(draft)
	check(t, err, nil)
	drafts[draftKey] = string(wire)
	encoded, err := recovery.EncodeDrafts(owner, drafts)
	check(t, err, nil)
	reopened, err := recovery.RestoreDrafts(owner, encoded)
	check(t, err, nil)
	if reopened[draftKey] != string(wire) {
		t.Fatal("recovery response lost")
	}
	_, err = target.Restored(agent)
	check(t, err, recovery.ErrDenied)
	_, err = target.History(agent)
	check(t, err, recovery.ErrDenied)
	history, err := target.History(owner)
	check(t, err, nil)
	if !bytes.Equal(history, out) {
		t.Fatal("restored history differs from preview")
	}
	again, err := tr.Apply(owner, target, key, hash, out)
	check(t, err, nil)
	if r != again {
		t.Fatal("duplicate restore")
	}
	_, err = tr.Apply(owner, target, project, hash, raw)
	check(t, err, recovery.ErrNotEmpty)
	p, err = tr.Preview(owner, target, key, raw)
	check(t, err, nil)
	if p.CanApply {
		t.Fatal("non-empty target")
	}
}

func TestLegacyBridge(t *testing.T) {
	if os.Getenv("WUMODE_LEGACY_PARITY") != "1" {
		t.Skip("requires Node and npm ci")
	}
	path, err := filepath.Abs("../../..")
	check(t, err, nil)
	t.Setenv("NODE_OPTIONS", "--invalid-flag-must-not-be-inherited")
	bridge := legacy.Bridge{Checkout: path}
	check(t, bridge.Validate([]byte("{}")), recovery.ErrInvalid)
	check(t, legacy.Bridge{Checkout: t.TempDir()}.Validate([]byte("{}")), legacy.ErrUnavailable)
	tr := recovery.Transfer{Graph: bridge, Decode: bridge.Decode}
	owner := access(authority.Owner)
	var doc struct{ Payload json.RawMessage }
	check(t, json.Unmarshal(fixture(t, "recovery"), &doc), nil)
	source := func(string, string) ([]byte, error) { return doc.Payload, nil }
	original := doc.Payload
	doc.Payload = bytes.Replace(original, []byte(`"name": "Fixture"`), []byte(`"name":"Fixture","unexpected_field":true`), 1)
	if bytes.Equal(doc.Payload, original) {
		t.Fatal("missing fixture project")
	}
	if _, _, err := tr.Export(owner, project, false, source); err == nil {
		t.Fatal("schema accepted extra project field")
	}
	doc.Payload = original
	raw, _, err := tr.Export(owner, project, false, source)
	check(t, err, nil)
	p, err := tr.Preview(owner, memory.NewRestoreTarget("workspace", "owner"), key, raw)
	check(t, err, nil)
	if p.Hash != hash {
		t.Fatal(p)
	}
	md, _, err := tr.Export(owner, project, true, source)
	check(t, err, nil)
	if !bytes.Contains(md, []byte(imageHash)) || bytes.Contains(md, []byte("iVBOR")) {
		t.Fatal("markdown projection")
	}
}

func TestDraftChangedBeforePublish(t *testing.T) {
	for _, exists := range []bool{false, true} {
		dir := t.TempDir()
		store := private.DraftFile{Directory: dir}
		name := filepath.Join(dir, "drafts.json")
		if exists {
			check(t, os.WriteFile(name, fixture(t, "private-drafts"), 0600), nil)
		}
		owner := access(authority.Owner)
		concurrent := owner
		newer := []byte(`{"owner":"another","drafts":{}}`)
		swapped := false
		concurrent.Current = func() authority.Identity {
			files, err := filepath.Glob(filepath.Join(dir, "draft-*.tmp"))
			check(t, err, nil)
			if len(files) > 0 && !swapped {
				swapped = true
				check(t, os.WriteFile(name, newer, 0600), nil)
			}
			return owner.Current()
		}
		v := "{}"
		err := store.Set(concurrent, "acb:draft:v1:new-project", &v)
		check(t, err, private.ErrDraftChanged)
		data, err := os.ReadFile(name)
		check(t, err, nil)
		if !swapped || !bytes.Equal(data, newer) {
			t.Fatal("lost competing draft file")
		}
	}
}

func TestDraftNewFileAndOwnerSwitch(t *testing.T) {
	store := private.DraftFile{Directory: t.TempDir()}
	owner := access(authority.Owner)
	draftKey := "acb:draft:v1:new-project"
	value := "{}"
	check(t, store.Set(owner, draftKey, &value), nil)
	changed := owner
	calls := 0
	changed.Current = func() authority.Identity {
		calls++
		id := owner.Current()
		if calls == 2 {
			id.ActorID = "different"
		}
		return id
	}
	check(t, store.Set(changed, draftKey, nil), recovery.ErrDenied)
	got, err := store.Load(owner)
	check(t, err, nil)
	if got[draftKey] != value {
		t.Fatal(got)
	}
}
