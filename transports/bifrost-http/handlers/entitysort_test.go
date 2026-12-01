package handlers

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	configstoreTables "github.com/maximhq/bifrost/framework/configstore/tables"
	"github.com/stretchr/testify/require"
	"github.com/valyala/fasthttp"
)

// listIDs calls handler with query and returns the ids under field, the total count and the status.
func listIDs(t *testing.T, handler fasthttp.RequestHandler, path, field, query string) ([]string, int, int) {
	t.Helper()
	var req fasthttp.Request
	req.SetRequestURI(path + "?" + query)
	ctx := &fasthttp.RequestCtx{}
	ctx.Init(&req, nil, nil)
	handler(ctx)
	if ctx.Response.StatusCode() != fasthttp.StatusOK {
		return nil, 0, ctx.Response.StatusCode()
	}
	var resp map[string]json.RawMessage
	require.NoError(t, json.Unmarshal(ctx.Response.Body(), &resp))
	var rows []struct {
		ID string `json:"id"`
	}
	require.NoError(t, json.Unmarshal(resp[field], &rows))
	var total int
	require.NoError(t, json.Unmarshal(resp["total_count"], &total))
	ids := make([]string, len(rows))
	for i, r := range rows {
		ids[i] = r.ID
	}
	return ids, total, fasthttp.StatusOK
}

func TestGetCustomers_Sort(t *testing.T) {
	store := newTestConfigStore(t)
	h := &GovernanceHandler{configStore: store}
	ctx := context.Background()
	base := time.Now().Add(-time.Hour)
	seed := func(id, name string, offset time.Duration, budgets ...configstoreTables.TableBudget) {
		require.NoError(t, store.CreateCustomer(ctx, &configstoreTables.TableCustomer{ID: id, Name: name, CreatedAt: base.Add(offset)}))
		for i := range budgets {
			budgets[i].CustomerID = &id
			require.NoError(t, store.CreateBudget(ctx, &budgets[i]))
		}
	}
	// 90% used.
	seed("c-a", "Bravo", 0, configstoreTables.TableBudget{ID: "b-a", MaxLimit: 100, CurrentUsage: 90, ResetDuration: "1M"})
	// 50% used, the most spent.
	seed("c-b", "alpha", time.Minute, configstoreTables.TableBudget{ID: "b-b", MaxLimit: 1000, CurrentUsage: 500, ResetDuration: "1M"})
	// $9 of $10, but a $90 override lifts the limit to $100: 9%.
	seed("c-c", "Charlie", 2*time.Minute, configstoreTables.TableBudget{
		ID: "b-c", MaxLimit: 10, CurrentUsage: 9, ResetDuration: "1M",
		OverrideAmount: 90, OverrideMode: configstoreTables.BudgetOverrideModeForever,
	})
	// No budget of its own; an access profile governs it at 70%.
	seed("c-d", "delta", 3*time.Minute)

	h.externalEntityGovernanceResolver = func(_ context.Context, kind string, _ []string) (map[string]ExternalGovernance, error) {
		require.Equal(t, "customer", kind)
		return map[string]ExternalGovernance{"c-d": {Budgets: []configstoreTables.TableBudget{{ID: "b-p", MaxLimit: 100, CurrentUsage: 70}}}}, nil
	}

	const path = "/api/governance/customers"
	ids, total, _ := listIDs(t, h.getCustomers, path, "customers", "sort_by=budget_used&order=desc&limit=25")
	require.Equal(t, 4, total)
	require.Equal(t, []string{"c-a", "c-d", "c-b", "c-c"}, ids)

	ids, _, _ = listIDs(t, h.getCustomers, path, "customers", "sort_by=budget_spent&order=desc&limit=25")
	require.Equal(t, []string{"c-b", "c-a", "c-d", "c-c"}, ids)

	ids, _, _ = listIDs(t, h.getCustomers, path, "customers", "sort_by=budget_limit&order=desc&limit=25")
	require.Equal(t, []string{"c-b", "c-a", "c-d", "c-c"}, ids, "the $100 limits (c-c's $10 plus its $90 override among them) order by amount spent")

	ids, _, _ = listIDs(t, h.getCustomers, path, "customers", "sort_by=name&limit=25")
	require.Equal(t, []string{"c-b", "c-a", "c-c", "c-d"}, ids, "names compare case-insensitively")

	ids, total, _ = listIDs(t, h.getCustomers, path, "customers", "sort_by=created_at&order=desc&limit=2&offset=1")
	require.Equal(t, 4, total)
	require.Equal(t, []string{"c-c", "c-b"}, ids)

	ids, _, _ = listIDs(t, h.getCustomers, path, "customers", "sort_by=rate_limit_used&limit=25")
	require.Equal(t, []string{"c-a", "c-b", "c-c", "c-d"}, ids, "nothing to compare keeps id order")

	_, _, status := listIDs(t, h.getCustomers, path, "customers", "sort_by=bogus")
	require.Equal(t, fasthttp.StatusBadRequest, status)
	_, _, status = listIDs(t, h.getCustomers, path, "customers", "sort_by=name&order=sideways")
	require.Equal(t, fasthttp.StatusBadRequest, status)
}

func TestGetTeams_Sort(t *testing.T) {
	store := newTestConfigStore(t)
	h := &GovernanceHandler{configStore: store}
	ctx := context.Background()
	seed := func(id, name string, rl *configstoreTables.TableRateLimit) {
		team := &configstoreTables.TableTeam{ID: id, Name: name}
		if rl != nil {
			require.NoError(t, store.CreateRateLimit(ctx, rl))
			team.RateLimitID = &rl.ID
		}
		require.NoError(t, store.CreateTeam(ctx, team))
	}
	seed("t-a", "Ops", tokenLimit("rl-a", 900, 1000))
	seed("t-b", "data", requestLimit("rl-b", 20, 100))
	seed("t-c", "Eng", nil)

	const path = "/api/governance/teams"
	ids, total, _ := listIDs(t, h.getTeams, path, "teams", "sort_by=rate_limit_used&order=desc&limit=25")
	require.Equal(t, 3, total)
	require.Equal(t, []string{"t-a", "t-b", "t-c"}, ids)

	ids, _, _ = listIDs(t, h.getTeams, path, "teams", "sort_by=rate_limit_requests&order=desc")
	require.Equal(t, []string{"t-b", "t-a", "t-c"}, ids, "teams without a request limit go last")

	ids, _, _ = listIDs(t, h.getTeams, path, "teams", "sort_by=name&order=desc")
	require.Equal(t, []string{"t-a", "t-c", "t-b"}, ids)
}
