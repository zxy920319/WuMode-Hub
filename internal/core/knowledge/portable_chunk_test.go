package knowledge

import (
	"encoding/json"
	"os"
	"slices"
	"testing"
)

func TestMemoryPortableChunkIDs(t *testing.T) {
	raw, err := os.ReadFile("../../../api/memory/chunk-vectors.json")
	if err != nil {
		t.Fatal(err)
	}
	var vectors []struct {
		Text, ID string
		Path     []string
	}
	if err = json.Unmarshal(raw, &vectors); err != nil {
		t.Fatal(err)
	}
	if len(vectors) != 2 {
		t.Fatal(len(vectors))
	}
	chunks := SplitDocument(Document{ID: "note:rain", Body: vectors[0].Text + vectors[1].Text, BodyLine: 1})
	if len(chunks) != len(vectors) {
		t.Fatal(chunks)
	}
	for i, c := range chunks {
		if c.ID != vectors[i].ID || !slices.Equal(c.HeadingPath, vectors[i].Path) {
			t.Fatal(c)
		}
	}
}
