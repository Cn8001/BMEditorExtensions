package lsp

import (
	"encoding/json"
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
	if err := json.Unmarshal(tidyCompletion(body), &m); err != nil {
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
	got := sortedLabels(t, tidyCompletion(body))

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
			} `json:"items"`
		} `json:"result"`
	}
	if err := json.Unmarshal(tidyCompletion(body), &m); err != nil {
		t.Fatal(err)
	}

	// Assert
	var got []string
	for _, it := range m.Result.Items {
		got = append(got, it.Detail)
	}
	if strings.Join(got, ",") != "macro,macro,void" {
		t.Fatalf("details: %q", got)
	}
}
