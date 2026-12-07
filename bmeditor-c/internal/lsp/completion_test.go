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
