package render

import (
	"bytes"
	"compress/flate"
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
)

func TestBlocks(t *testing.T) {
	// Arrange
	text := "' title\n@startuml\nA -> B\n@enduml\n\n@startmindmap\n* root\n@endmindmap\n@startuml\nC -> D"

	// Act
	got := Blocks(text)

	// Assert
	want := []Block{
		{Text: "@startuml\nA -> B\n@enduml", Line: 1},
		{Text: "@startmindmap\n* root\n@endmindmap", Line: 5},
		{Text: "@startuml\nC -> D\n@enduml", Line: 8},
	}
	if len(got) != len(want) {
		t.Fatalf("got %d blocks, want %d: %+v", len(got), len(want), got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("block %d: got %+v, want %+v", i, got[i], want[i])
		}
	}
}

func TestBlocksWithoutStart(t *testing.T) {
	// Act
	got := Blocks("A -> B\r\n")

	// Assert
	if len(got) != 1 || got[0].Text != "@startuml\nA -> B\n\n@enduml" || got[0].Line != -1 {
		t.Fatalf("got %+v", got)
	}
	if len(Blocks("  \n")) != 0 {
		t.Fatal("blank text has no diagram")
	}
}

func TestEncode(t *testing.T) {
	// Act
	got := Encode("Bob -> Alice : hellö")

	// Assert: PlantUML's alphabet, and the text back when decoded.
	if strings.ContainsAny(got, "+/=") {
		t.Fatalf("not PlantUML's base64: %s", got)
	}
	raw, err := encoding.DecodeString(got)
	if err != nil {
		t.Fatal(err)
	}
	text, err := io.ReadAll(flate.NewReader(bytes.NewReader(raw)))
	if err != nil || string(text) != "Bob -> Alice : hellö" {
		t.Fatalf("got %q, %v", text, err)
	}
}

func TestRenderThroughServer(t *testing.T) {
	// Arrange: a server that draws everything, and an error on line 2 of the second diagram.
	n := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n++
		if !strings.HasPrefix(r.URL.Path, "/plantuml/svg/") {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "image/svg+xml")
		if n == 2 {
			w.Header().Set("X-PlantUML-Diagram-Error", "Syntax Error?")
			w.Header().Set("X-PlantUML-Diagram-Error-Line", "2")
			w.WriteHeader(http.StatusBadRequest)
		}
		_, _ = w.Write([]byte("<svg/>"))
	}))
	defer srv.Close()

	// Act
	got, err := New().Render(context.Background(), Config{With: "server", Server: srv.URL + "/plantuml/"}, "@startuml\nA -> B\n@enduml\n@startuml\nfoo\n@enduml")

	// Assert
	if err != nil {
		t.Fatal(err)
	}
	want := []Diagram{{SVG: "<svg/>", Line: 0}, {SVG: "<svg/>", Error: "Syntax Error?", Line: 4}}
	if len(got) != 2 || got[0] != want[0] || got[1] != want[1] {
		t.Fatalf("got %+v, want %+v", got, want)
	}
}

func TestNoPlantUML(t *testing.T) {
	// Arrange: no plantuml on the PATH.
	t.Setenv("PATH", t.TempDir())

	// Act
	_, err := New().Render(context.Background(), Config{}, "A -> B")

	// Assert
	if err != ErrNoPlantUML {
		t.Fatalf("got %v", err)
	}
}

// TestLocal runs the real PlantUML when PLANTUML_JAR names a jar.
func TestLocal(t *testing.T) {
	jar := os.Getenv("PLANTUML_JAR")
	if jar == "" {
		t.Skip("PLANTUML_JAR not set")
	}
	r := New()
	defer r.Close()

	// Act
	got, err := r.Render(context.Background(), Config{With: "jar", Jar: jar, Dir: t.TempDir()}, "@startuml\nBob -> Alice : hello\n@enduml\n@startuml\nfoo bar ->\n@enduml\n")

	// Assert
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || !strings.Contains(got[0].SVG, "<svg") || got[0].Error != "" || got[1].Error == "" || got[1].Line != 4 {
		t.Fatalf("got %+v", got)
	}
}

func TestJarNotSet(t *testing.T) {
	// Act
	_, err := New().Render(context.Background(), Config{With: "jar"}, "A -> B")

	// Assert
	if err == nil || !strings.Contains(err.Error(), "no plantuml.jar") {
		t.Fatalf("got %v", err)
	}
}
