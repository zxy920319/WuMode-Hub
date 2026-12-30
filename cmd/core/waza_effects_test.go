package main

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"github.com/google/uuid"
	db "github.com/zxy920319/WuMode-Hub/internal/adapters/postgres"
	"hash/crc32"
	"testing"
)

func sampleEffect(t *testing.T) []byte {
	t.Helper()
	var buf bytes.Buffer
	z := zip.NewWriter(&buf)
	data := []byte(`{"version":1,"timeline":{"version":1,"name":"Flash","duration":400,"curve":[0,0],"layers":[{"shape":"ring","start":0,"end":400,"from":0,"size":12,"color":"#ffffff"}]},"kind":null,"count":0,"fps":24,"sound":null,"offset":0}`)
	w, err := z.CreateRaw(&zip.FileHeader{Name: "manifest.json", Method: zip.Store, CRC32: crc32.ChecksumIEEE(data), CompressedSize64: uint64(len(data)), UncompressedSize64: uint64(len(data)), ReaderVersion: 20, CreatorVersion: 20, ModifiedDate: 33})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = w.Write(data); err != nil {
		t.Fatal(err)
	}
	if err = z.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}
func testEffectAPI(t *testing.T, ws uuid.UUID, call func(promptRequest, int) json.RawMessage) {
	t.Helper()
	id, prompt := uuid.New(), uuid.New()
	data := sampleEffect(t)
	publish := func(b []byte, version int64, status int) {
		upload := uuid.New()
		for i, chunk := range [][]byte{b[:20], b[20:]} {
			r := promptRequest{Kind: "effect_stage", Key: uuid.New(), Effect: &db.EffectRequest{Upload: upload, Part: i, Data: chunk}}
			call(r, 200)
			call(r, 200)
		}
		r := promptRequest{Kind: "effect_publish", Key: uuid.New(), Effect: &db.EffectRequest{ID: id, Version: version, Upload: upload, SHA: fmt.Sprintf("%x", sha256.Sum256(b))}}
		call(r, status)
		if status == 200 {
			call(r, status)
		}
	}
	bad := bytes.Clone(data)
	bad[55] ^= 1
	publish(bad, 0, 422)
	publish(data, 0, 200)
	publish(data, 0, 409)
	call(promptRequest{Kind: "save", ID: prompt, Key: uuid.New(), Title: "One", Body: "Original"}, 200)
	e := &db.EffectRequest{ID: id, Version: 1}
	bind := promptRequest{Kind: "effect_bind", Key: uuid.New(), ID: prompt, Version: 1, Effect: e}
	call(bind, 200)
	call(bind, 200)
	bind.Key = uuid.New()
	call(bind, 409)
	call(promptRequest{Kind: "save", ID: prompt, Key: uuid.New(), Version: 2, Title: "New", Body: "Current"}, 200)
	publish(data, 1, 200)
	var list []struct {
		Version int
		Refs    []struct{ Title string }
	}
	if json.Unmarshal(call(promptRequest{Kind: "effect_list", Effect: &db.EffectRequest{}}, 200), &list) != nil || len(list) != 2 || len(list[0].Refs) != 0 || len(list[1].Refs) != 1 || list[1].Refs[0].Title != "New" {
		t.Fatal("reference changed")
	}
	var part struct{ Data []byte }
	if json.Unmarshal(call(promptRequest{Kind: "effect_get", Effect: e}, 200), &part) != nil || !bytes.Equal(part.Data, data) {
		t.Fatal("asset mismatch")
	}
	check := func(want bool) {
		s := &syncRequest{Workspace: ws}
		for {
			var page struct {
				Items []struct {
					ID       uuid.UUID
					Revision string
					Body     string
					Effect   *db.EffectRequest
				}
				Next     *uuid.UUID
				Snapshot string
			}
			if json.Unmarshal(call(promptRequest{Kind: "sync", Sync: s}, 200), &page) != nil {
				t.Fatal("sync")
			}
			for _, p := range page.Items {
				if p.ID == prompt {
					s.Known = map[uuid.UUID]string{prompt: p.Revision}
					if p.Body != "Current" || (p.Effect != nil) != want || want && (p.Effect.ID != id || p.Effect.Version != 1 || p.Effect.SHA != fmt.Sprintf("%x", sha256.Sum256(data))) {
						t.Fatal("binding mismatch")
					}
					break
				}
			}
			if s.Known != nil {
				var again struct {
					Items []struct {
						ID     uuid.UUID
						Body   string
						Effect *db.EffectRequest
					}
				}
				if json.Unmarshal(call(promptRequest{Kind: "sync", Sync: s}, 200), &again) != nil {
					t.Fatal("incremental")
				}
				for _, p := range again.Items {
					if p.ID == prompt && p.Body == "" && (p.Effect != nil) == want && (!want || p.Effect.ID == id && p.Effect.Version == 1 && p.Effect.SHA == fmt.Sprintf("%x", sha256.Sum256(data))) {
						return
					}
				}
				t.Fatal("incremental binding")
			}
			if page.Next == nil {
				t.Fatal("missing prompt")
			}
			s.After, s.Snapshot = page.Next, page.Snapshot
		}
	}
	check(true)
	del := promptRequest{Kind: "effect_delete", Key: uuid.New(), Effect: e}
	call(del, 422)
	bind.Key, bind.Version, bind.Effect = uuid.New(), 3, &db.EffectRequest{}
	call(bind, 200)
	check(false)
	del.Key = uuid.New()
	call(del, 200)
	call(promptRequest{Kind: "effect_get", Effect: e}, 404)
}

func TestEffectRequestBounds(t *testing.T) {
	r := promptRequest{Kind: "effect_stage", Key: uuid.New(), Effect: &db.EffectRequest{Upload: uuid.New(), Data: make([]byte, db.ChunkSize)}}
	if !r.valid() {
		t.Fatal("valid upload")
	}
	r.Combo = true
	if r.valid() {
		t.Fatal("combo")
	}
	r.Combo = false
	r.Effect.Part = db.MaxWaza / db.ChunkSize
	if r.valid() {
		t.Fatal("oversized archive")
	}
	r.Effect.Part = 0
	r.Effect.Data = append(r.Effect.Data, 0)
	if r.valid() {
		t.Fatal("oversized part")
	}
}
