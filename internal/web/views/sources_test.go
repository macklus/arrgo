package views

import (
	"context"
	"strings"
	"testing"
)

func TestSourceItemsReloadsWhilePolling(t *testing.T) {
	var b strings.Builder
	SourceItems(7, SourceStatus{Items: 1234, Polling: true}).Render(context.Background(), &b)
	if s := b.String(); !strings.Contains(s, `hx-get="/settings/sources/7/items"`) || !strings.Contains(s, `every 5s`) || !strings.Contains(s, "1234") {
		t.Fatalf("polling cell: %s", s)
	}
	b.Reset()
	SourceItems(7, SourceStatus{Items: 1500}).Render(context.Background(), &b)
	if s := b.String(); strings.Contains(s, "hx-get") || !strings.Contains(s, "1500") || !strings.Contains(s, `id="items-7"`) {
		t.Fatalf("idle cell: %s", s)
	}
}
