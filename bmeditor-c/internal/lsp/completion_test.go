package lsp

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"
)

func TestTidyCompletion_TheProjectsNamesBeforeTheSystems(t *testing.T) {
	// Arrange: clangd ranks the system's memcpy and strcpy first.
	body := []byte(strings.ReplaceAll(`{"jsonrpc":"2.0","id":2,"result":{"isIncomplete":false,"items":[
		{"label":"memcpy","kind":3,"sortText":"3f000000memcpy","documentation":{"kind":"markdown","value":"From '<string.h>'\n\nCopy N bytes."}},
		{"label":"strcpy","kind":3,"sortText":"3f100000strcpy","documentation":"From <string.h>"},
		{"label":"my_copy","kind":3,"sortText":"40000000my_copy"},
		{"label":"mine_copy","kind":3,"sortText":"41000000mine_copy","documentation":{"kind":"markdown","value":"From '\"mine.h\"'"}}]}}`, "'", "`"))

	// Act
	var m struct {
		Result struct {
			Items []struct {
				Label    string `json:"label"`
				SortText string `json:"sortText"`
			} `json:"items"`
		} `json:"result"`
	}
	if err := json.Unmarshal(tidyCompletion(body, completion{}), &m); err != nil {
		t.Fatal(err)
	}
	items := m.Result.Items
	slices.SortFunc(items, func(a, b struct {
		Label    string `json:"label"`
		SortText string `json:"sortText"`
	}) int {
		return strings.Compare(a.SortText, b.SortText)
	})

	// Assert
	var order []string
	for _, it := range items {
		order = append(order, it.Label)
	}
	if got := strings.Join(order, " "); got != "my_copy mine_copy memcpy strcpy" {
		t.Fatalf("by sortText: %s", got)
	}
}

func TestTidyCompletion_ATypeBeforeItsConstructors(t *testing.T) {
	// Arrange: in an expression clangd ranks FString's constructors above
	// the class.
	body := []byte(`{"jsonrpc":"2.0","id":2,"result":{"isIncomplete":false,"items":[
		{"label":"FString(const TCHAR *Str)","filterText":"FString","kind":4,"sortText":"3f000000FString"},
		{"label":"FString()","filterText":"FString","kind":4,"sortText":"3f100000FString"},
		{"label":"FStringView","kind":7,"sortText":"3f800000FStringView"},
		{"label":"FString","kind":7,"sortText":"40000000FString"},
		{"label":"FVector(double)","filterText":"FVector","kind":4,"sortText":"3f000000FVector"}]}}`)

	// Act
	got := sortedLabels(t, tidyCompletion(body, completion{}))

	// Assert: FVector has no class in the list, so its constructor keeps
	// its place.
	if want := "FVector(double) FStringView FString FString(const TCHAR *Str) FString()"; got != want {
		t.Fatalf("by sortText:\n got %s\nwant %s", got, want)
	}
}

func sortedLabels(t *testing.T, body []byte) string {
	t.Helper()
	var m struct {
		Result struct {
			Items []struct {
				Label    string `json:"label"`
				SortText string `json:"sortText"`
			} `json:"items"`
		} `json:"result"`
	}
	if err := json.Unmarshal(body, &m); err != nil {
		t.Fatal(err)
	}
	items := m.Result.Items
	slices.SortStableFunc(items, func(a, b struct {
		Label    string `json:"label"`
		SortText string `json:"sortText"`
	}) int {
		return strings.Compare(a.SortText, b.SortText)
	})
	var order []string
	for _, it := range items {
		order = append(order, it.Label)
	}
	return strings.Join(order, " ")
}

func TestInLiteral(t *testing.T) {
	cases := []struct {
		line string
		want bool
	}{
		{`  LogImpl("f`, true},
		{`  UE_LOG(LogTemp, Warning, TEXT("Hello %s`, true},
		{`  FString S = TEXT("a\"b`, true},
		{`  char c = 'x`, true},
		{`  auto s = u8"x`, true},
		{`  auto r = R"(a "b`, true},
		{`  auto r = R"x(a )" b`, true},
		{`  auto r = R"(a)" + f`, false},
		{`  Foo("a", "b") + ba`, false},
		{`  int n = 1'000'000 + co`, false},
		{`  double d = 1e-5 + co`, false},
		{`  int x = 0x1'F + co`, false},
		{`  char c = '\'' + co`, false},
		{`  // a "comment`, false},
		{`  /* "x */ fo`, false},
		{`  /* "x`, false},
		{`#include "Game/My`, false},
		{`#  include <vec`, false},
		{`#import "Foo`, false},
		{`#if __has_include("foo`, false},
		{`#error "oops`, true},
		{`  FColor::`, false},
		{``, false},
	}
	for _, c := range cases {
		if got := inLiteral(c.line, false); got != c.want {
			t.Errorf("inLiteral(%q) = %v, want %v", c.line, got, c.want)
		}
	}
	// In C, R"( is R and a string: the string ends at its quote.
	for line, want := range map[string]bool{`  f(R"(a)" + R"(b`: true, `  f(R"(a)" + co`: false, `  f(R"(a)b" + co`: false} {
		if got := inLiteral(line, true); got != want {
			t.Errorf("C: inLiteral(%q) = %v, want %v", line, got, want)
		}
	}
}

func TestTidyCompletion_MacrosSayMacro(t *testing.T) {
	// Arrange: clangd's UE_LOG, PLATFORM_WINDOWS and a function, in C or C++.
	body := []byte(`{"jsonrpc":"2.0","id":2,"result":{"isIncomplete":false,"items":[
		{"label":"UE_LOG(CategoryName, Verbosity, Format, ...)","filterText":"UE_LOG","kind":3,"insertTextFormat":2,"sortText":"1"},
		{"label":"PLATFORM_WINDOWS","kind":1,"sortText":"2"},
		{"label":"LogImpl(const TCHAR *Fmt, ...)","filterText":"LogImpl","kind":3,"detail":"void","sortText":"3"}]}}`)

	// Act
	var m struct {
		Result struct {
			Items []struct {
				Label  string `json:"label"`
				Detail string `json:"detail"`
				Kind   int    `json:"kind"`
			} `json:"items"`
		} `json:"result"`
	}
	if err := json.Unmarshal(tidyCompletion(body, completion{}), &m); err != nil {
		t.Fatal(err)
	}

	// Assert: PLATFORM_WINDOWS is a constant, UE_LOG stays a function.
	var got []string
	for _, it := range m.Result.Items {
		got = append(got, fmt.Sprintf("%s %d", it.Detail, it.Kind))
	}
	if strings.Join(got, ",") != "macro 3,macro 21,void 3" {
		t.Fatalf("details and kinds: %q", got)
	}
}

func TestTidyCompletion_WhatIsNearlyTypedOutComesFirst(t *testing.T) {
	// Arrange: clangd's own scores for UE_LO in an Unreal file, and a
	// variable of the function, which it scores far higher.
	body := []byte(`{"jsonrpc":"2.0","id":2,"result":{"isIncomplete":false,"items":[
		{"label":"UE_LOG_EXPAND_IS_FATAL_SetColor(ActiveBlock, InactiveBlock)","filterText":"UE_LOG_EXPAND_IS_FATAL_SetColor","kind":3,"sortText":"4057e475UE_LOG_EXPAND_IS_FATAL_SetColor"},
		{"label":"UE_LOG_ACTIVE(CategoryName, Verbosity)","filterText":"UE_LOG_ACTIVE","kind":3,"sortText":"40a80791UE_LOG_ACTIVE"},
		{"label":"UE_LOG(CategoryName, Verbosity, Format, ...)","filterText":"UE_LOG","kind":3,"sortText":"40a80791UE_LOG"},
		{"label":"ue_local_count","kind":6,"detail":"int","sortText":"3f84bcc1ue_local_count"}]}}`)

	// Act
	got := sortedLabels(t, tidyCompletion(body, completion{word: "UE_LO"}))

	// Assert: UE_LOG first after the variable; the other two weigh about
	// the same (0.527 and 0.523).
	want := "ue_local_count UE_LOG(CategoryName, Verbosity, Format, ...) UE_LOG_EXPAND_IS_FATAL_SetColor(ActiveBlock, InactiveBlock) UE_LOG_ACTIVE(CategoryName, Verbosity)"
	if got != want {
		t.Fatalf("by sortText:\n got %s\nwant %s", got, want)
	}
}

func TestTidyCompletion_ClangdsOrderWithoutAWord(t *testing.T) {
	// After FColor:: or one letter, nothing tells the names apart yet.
	body := []byte(`{"jsonrpc":"2.0","id":2,"result":{"isIncomplete":false,"items":[
		{"label":"char","kind":14,"sortText":"3f000000char"},
		{"label":"cos(double x)","filterText":"cos","kind":3,"detail":"double","sortText":"3f100000cos"}]}}`)

	for _, word := range []string{"", "c"} {
		if got := sortedLabels(t, tidyCompletion(body, completion{word: word})); got != "char cos(double x)" {
			t.Errorf("word %q: %s", word, got)
		}
	}
}

func TestScoreEncodingIsClangds(t *testing.T) {
	// 40a80791 is clangd's sortText head for a score of about 0.84.
	got := -decodeScore(0x40a80791)
	if got < 0.84 || got > 0.85 {
		t.Fatalf("decoded %v", got)
	}
	if enc := encodeScore(-got); enc != 0x40a80791 {
		t.Fatalf("encoded back %08x", enc)
	}
}

func TestTypedWord(t *testing.T) {
	for line, want := range map[string]string{"  UE_LO": "UE_LO", "FColor::": "", "  x = FStr": "FStr", "": "", "a.b_2": "b_2"} {
		if got := typedWord(line); got != want {
			t.Errorf("typedWord(%q) = %q, want %q", line, got, want)
		}
	}
}

func TestTidyCompletion_KeepsTheBestOfAWiderList(t *testing.T) {
	// Arrange: clangd's sortTexts for DrawDebug in an actor's Tick. Names
	// that only hold the word rank above DrawDebugSphere.
	body := []byte(`{"jsonrpc":"2.0","id":2,"result":{"isIncomplete":false,"items":[
		{"label":"FRigUnit_DrawDebugCircleTick","kind":22,"sortText":"413d2a19FRigUnit_DrawDebugCircleTick"},
		{"label":"UDrawDebugLibrary","kind":7,"sortText":"415f8051UDrawDebugLibrary"},
		{"label":"EDrawDebugSceneDepthPriorityGroup","kind":13,"sortText":"40d1cb8fEDrawDebugSceneDepthPriorityGroup"},
		{"label":"drawdebug_impl()","filterText":"drawdebug_impl","kind":3,"detail":"void","sortText":"41500000drawdebug_impl"},
		{"label":"DrawDebugSphere(const UWorld *InWorld)","filterText":"DrawDebugSphere","kind":3,"detail":"void","sortText":"411cfe6dDrawDebugSphere"},
		{"label":"DrawDebugComponents()","filterText":"DrawDebugComponents","kind":2,"detail":"void","sortText":"40641e66DrawDebugComponents"}]}}`)

	// Act
	var m struct {
		Result struct {
			IsIncomplete bool `json:"isIncomplete"`
			Items        []struct {
				FilterText string `json:"filterText"`
			} `json:"items"`
		} `json:"result"`
	}
	if err := json.Unmarshal(tidyCompletion(body, completion{word: "DrawDebug", keep: 3}), &m); err != nil {
		t.Fatal(err)
	}

	// Assert: what starts with the word first, in its case first; the
	// editor is told there is more.
	var got []string
	for _, it := range m.Result.Items {
		got = append(got, it.FilterText)
	}
	if strings.Join(got, " ") != "DrawDebugComponents DrawDebugSphere drawdebug_impl" || !m.Result.IsIncomplete {
		t.Fatalf("kept %q, incomplete %v", got, m.Result.IsIncomplete)
	}
}

func TestTidyCompletion_EveryListIsIncomplete(t *testing.T) {
	for _, body := range []string{
		`{"jsonrpc":"2.0","id":2,"result":{"isIncomplete":false,"items":[{"label":"x","kind":6,"detail":"int"}]}}`,
		`{"jsonrpc":"2.0","id":2,"result":[{"label":"x","kind":6,"detail":"int"}]}`,
	} {
		var m struct {
			Result struct {
				IsIncomplete bool `json:"isIncomplete"`
				Items        []struct {
					Label string `json:"label"`
				} `json:"items"`
			} `json:"result"`
		}
		if err := json.Unmarshal(tidyCompletion([]byte(body), completion{word: "x"}), &m); err != nil {
			t.Fatalf("%s: %v", body, err)
		}
		if !m.Result.IsIncomplete || len(m.Result.Items) != 1 || m.Result.Items[0].Label != "x" {
			t.Errorf("%s: became %+v", body, m.Result)
		}
	}
	if got := string(tidyCompletion([]byte(`{"jsonrpc":"2.0","id":2,"result":null}`), completion{word: "x"})); got != `{"jsonrpc":"2.0","id":2,"result":null}` {
		t.Errorf("no result became %s", got)
	}
}

func TestCompletionLimit(t *testing.T) {
	for word, want := range map[string]int{"": 0, "D": 0, "Dr": 500, "UE_": 500, "Draw": 1000, "DrawDebug": 1000} {
		if got := completionLimit(word); got != want {
			t.Errorf("completionLimit(%q) = %d, want %d", word, got, want)
		}
	}
}

func TestWithLimit(t *testing.T) {
	body := []byte(`{"jsonrpc":"2.0","id":7,"method":"textDocument/completion","params":{"textDocument":{"uri":"file:///w/a.cpp"},"position":{"line":1,"character":4}}}`)

	var m struct {
		ID     int `json:"id"`
		Params struct {
			Position struct{ Line, Character int } `json:"position"`
			Limit    int                           `json:"limit"`
		} `json:"params"`
	}
	if err := json.Unmarshal(withLimit(body, 500), &m); err != nil {
		t.Fatal(err)
	}
	if m.ID != 7 || m.Params.Limit != 500 || m.Params.Position.Line != 1 || m.Params.Position.Character != 4 {
		t.Fatalf("became %+v", m)
	}
}

func TestInDirectiveText(t *testing.T) {
	for line, want := range map[string]bool{
		"#pragma ": true, "#pragma on": true, "  #  pragma once": true, "#pragma warning(dis": true,
		"#error some te": true, "#warning x": true,
		"#pra": false, "#pragma": false, "#pragmax": false, "#if WITH_ED": false, "#include \"A": false,
		"int pragma = on": false, "": false,
	} {
		if got := inDirectiveText(line); got != want {
			t.Errorf("inDirectiveText(%q) = %v, want %v", line, got, want)
		}
	}
}
