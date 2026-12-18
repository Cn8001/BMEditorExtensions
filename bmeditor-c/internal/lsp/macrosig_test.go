package lsp

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
)

func TestFindCall(t *testing.T) {
	for text, want := range map[string]string{
		"DRAW_Vector(":                           "DRAW_Vector 0",
		"\tDRAW_Vector(GetActorLocation(), ":     "DRAW_Vector 1",
		"DRAW_Vector(GetActorLocation(":          "GetActorLocation 0",
		"DRAW_Vector(a,\n  b":                    "DRAW_Vector 1",
		"f((a, b), ":                             "f 1",
		`f("a, b", `:                             "f 1",
		`f('(', `:                                "f 1",
		"f(x /* , */, ":                          "f 1",
		"f(x, // a, b\n y, ":                     "f 2",
		"UE_LOG (LogTemp, ":                      "UE_LOG 1",
		"void g() { f(":                          "f 0",
		"if (x":                                  "",
		"f(a); ":                                 "",
		"x = {1, ":                               "",
		"f(\"unclosed, ":                         "",
		"// f(":                                  "",
		"f(1, g[":                                "",
		"3(":                                     "",
		"FString::Printf(TEXT(\"%d\"), ":         "Printf 1",
		"GetWorld()->SpawnActor<AActor>(Class, ": "SpawnActor 1",
	} {
		got := ""
		if start, name, active, ok := findCall(text, len(text)); ok {
			got = fmt.Sprintf("%s %d", name, active)
			if text[start:start+len(name)] != name {
				t.Errorf("findCall(%q): start %d is not the name's", text, start)
			}
		}
		if got != want {
			t.Errorf("findCall(%q) = %q, want %q", text, got, want)
		}
	}
}

// hoverOf is clangd's answer to a hover, with its markdown.
func hoverOf(markdown string) []byte {
	b, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": "h", "result": map[string]any{"contents": map[string]any{"kind": "markdown", "value": markdown}}})
	return b
}

func TestMacroSignature(t *testing.T) {
	// clangd 23's hover on DRAW_Vector in an Unreal file.
	drawVector := hoverOf("### macro `DRAW_Vector`\n\nprovided by `\"__preamble_patch__.h\"`\n\n---\n```cpp\n#define DRAW_Vector(StartLocation, EndLocation)                                \\\n  if (GetWorld()) {                                                            \\\n    DrawDebugLine(GetWorld(), StartLocation, EndLocation, FColor::Red, true,   \\\n                  -1.0f, 0, 1.f);                                              \\\n  }\n```")
	ueLog := hoverOf("### macro `UE_LOG`\n\n---\n```cpp\n#define UE_LOG(CategoryName, Verbosity, Format, ...) UE_PRIVATE_LOG(...)\n```")
	for _, c := range []struct {
		hover  []byte
		name   string
		active int
		want   string
	}{
		{drawVector, "DRAW_Vector", 1, "DRAW_Vector(StartLocation, EndLocation) [12 25] [27 38] active 1"},
		{drawVector, "DRAW_Vector", 0, "DRAW_Vector(StartLocation, EndLocation) [12 25] [27 38] active 0"},
		{ueLog, "UE_LOG", 5, "UE_LOG(CategoryName, Verbosity, Format, ...) [7 19] [21 30] [32 38] [40 43] active 3"},
		{hoverOf("### macro `NOW`\n\n---\n```cpp\n#define NOW() Clock()\n```"), "NOW", 0, "NOW() active -"},
		{hoverOf("### function `DrawDebugLine`\n\n---\n→ `void`\n```cpp\nvoid DrawDebugLine(const UWorld *InWorld)\n```"), "DrawDebugLine", 0, "not a macro"},
		{hoverOf("### macro `CALL`\n\n---\n```cpp\n#define CALL DoCall\n```"), "CALL", 0, "not a macro"},
		{[]byte(`{"jsonrpc":"2.0","id":"h","result":null}`), "X", 0, "not a macro"},
	} {
		got := "not a macro"
		if sig, ok := macroSignature(c.hover, c.name, c.active); ok {
			b, _ := json.Marshal(sig)
			var m struct {
				Signatures []struct {
					Label           string `json:"label"`
					ActiveParameter *int   `json:"activeParameter"`
					Parameters      []struct {
						Label []int `json:"label"`
					} `json:"parameters"`
				} `json:"signatures"`
			}
			_ = json.Unmarshal(b, &m)
			s := m.Signatures[0]
			parts := []string{s.Label}
			for _, p := range s.Parameters {
				parts = append(parts, fmt.Sprint(p.Label))
			}
			active := "-"
			if s.ActiveParameter != nil {
				active = fmt.Sprint(*s.ActiveParameter)
			}
			got = strings.Join(append(parts, "active", active), " ")
		}
		if got != c.want {
			t.Errorf("%s at %d: %s, want %s", c.name, c.active, got, c.want)
		}
	}
}
