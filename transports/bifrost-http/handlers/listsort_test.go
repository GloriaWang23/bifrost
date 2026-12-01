package handlers

import (
	"testing"

	configstoreTables "github.com/maximhq/bifrost/framework/configstore/tables"
	"github.com/stretchr/testify/require"
)

type sortRow struct {
	id  string
	key ListSortKey
}

func sortedIDs(rows []sortRow, desc bool) []string {
	SortListRows(rows, func(r *sortRow) ListSortKey { return r.key }, func(r *sortRow) string { return r.id }, desc)
	ids := make([]string, len(rows))
	for i := range rows {
		ids[i] = rows[i].id
	}
	return ids
}

func TestSortListRows_MissingValuesLastBothWays(t *testing.T) {
	rows := func() []sortRow {
		return []sortRow{
			{"none", ListSortKey{}},
			{"low", NumberSortKey(1)},
			{"high", NumberSortKey(5)},
			{"tie-b", NumberSortKey(3)},
			{"tie-a", NumberSortKey(3)},
		}
	}
	require.Equal(t, []string{"low", "tie-a", "tie-b", "high", "none"}, sortedIDs(rows(), false))
	require.Equal(t, []string{"high", "tie-a", "tie-b", "low", "none"}, sortedIDs(rows(), true), "ties keep id order in both directions")
}

func TestUsageSortKey_MultipleRateLimitsTakeTheFullest(t *testing.T) {
	key := UsageSortKey(nil, []*configstoreTables.TableRateLimit{tokenLimit("a", 10, 100), tokenLimit("b", 600, 1000), nil}, SortRateLimitUsed)
	require.True(t, key.Present)
	require.InDelta(t, 0.6, key.Primary, 1e-9)

	key = UsageSortKey(nil, []*configstoreTables.TableRateLimit{tokenLimit("a", 10, 100), tokenLimit("b", 600, 1000)}, SortRateLimitTokens)
	require.InDelta(t, 600, key.Primary, 1e-9)

	require.False(t, UsageSortKey(nil, nil, SortBudgetUsed).Present)
}

func TestPageOf(t *testing.T) {
	rows := []int{1, 2, 3, 4, 5}
	require.Equal(t, []int{3, 4}, PageOf(rows, 2, 2))
	require.Equal(t, []int{5}, PageOf(rows, 4, 10))
	require.Empty(t, PageOf(rows, 9, 2))
	require.Equal(t, []int{2, 3, 4, 5}, PageOf(rows, 1, 0))
}
