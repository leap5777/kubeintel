package api

import (
	"encoding/json"
	"fmt"
	"net/http"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

type AssetHandler struct{ Pool *pgxpool.Pool }

// GET /api/v1/assets/summary
// Query params: cluster_id (optional), date (default yesterday)
func (h *AssetHandler) Summary(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	clusterID := queryString(r, "cluster_id")
	yesterday := time.Now().UTC().Truncate(24 * time.Hour).AddDate(0, 0, -1)
	date, err := queryDate(r, "date", yesterday)
	if err != nil {
		writeError(w, 400, err.Error())
		return
	}

	type typeAgg struct {
		AssetType   string  `json:"asset_type"`
		Count       int     `json:"count"`
		DailyCost   float64 `json:"daily_cost"`
		MonthlyCost float64 `json:"monthly_cost"`
	}

	monthStart := date.AddDate(0, 0, -29)
	var query string
	var args []any

	if clusterID != "" {
		query = `
			SELECT a.asset_type, COUNT(*) AS cnt, COALESCE(SUM(a.cost),0) AS daily,
				COALESCE(SUM(am.monthly_cost),0) AS monthly
			FROM asset_daily_costs a
			LEFT JOIN (
				SELECT asset_type, asset_name, cluster_id, SUM(cost) AS monthly_cost
				FROM asset_daily_costs
				WHERE cluster_id=$1 AND date >= $3 AND date <= $2
				GROUP BY asset_type, asset_name, cluster_id
			) am ON am.asset_type=a.asset_type AND am.asset_name=a.asset_name AND am.cluster_id=a.cluster_id
			WHERE a.cluster_id=$1 AND a.date=$2
			GROUP BY a.asset_type ORDER BY daily DESC`
		args = []any{clusterID, date, monthStart}
	} else {
		query = `
			SELECT a.asset_type, COUNT(*) AS cnt, COALESCE(SUM(a.cost),0) AS daily,
				COALESCE(SUM(am.monthly_cost),0) AS monthly
			FROM asset_daily_costs a
			LEFT JOIN (
				SELECT asset_type, asset_name, cluster_id, SUM(cost) AS monthly_cost
				FROM asset_daily_costs
				WHERE date >= $2 AND date <= $1
				GROUP BY asset_type, asset_name, cluster_id
			) am ON am.asset_type=a.asset_type AND am.asset_name=a.asset_name AND am.cluster_id=a.cluster_id
			WHERE a.date=$1
			GROUP BY a.asset_type ORDER BY daily DESC`
		args = []any{date, monthStart}
	}

	rows, err := h.Pool.Query(ctx, query, args...)
	if err != nil {
		writeError(w, 500, err.Error())
		return
	}
	defer rows.Close()

	result := make([]typeAgg, 0)
	var totalCount int
	var totalDaily, totalMonthly float64
	for rows.Next() {
		var a typeAgg
		rows.Scan(&a.AssetType, &a.Count, &a.DailyCost, &a.MonthlyCost)
		totalCount += a.Count
		totalDaily += a.DailyCost
		totalMonthly += a.MonthlyCost
		result = append(result, a)
	}

	writeJSON(w, 200, map[string]any{
		"date":          date.Format("2006-01-02"),
		"total_count":   totalCount,
		"total_daily":   totalDaily,
		"total_monthly": totalMonthly,
		"by_type":       result,
	})
}

// GET /api/v1/assets
// Query params: cluster_id (optional), asset_type (optional: node|pv|lb|eks_cluster), date (default yesterday),
//               page (default 1), page_size (default 50)
func (h *AssetHandler) List(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	clusterID := queryString(r, "cluster_id")
	assetType := queryString(r, "asset_type")
	yesterday := time.Now().UTC().Truncate(24 * time.Hour).AddDate(0, 0, -1)
	date, err := queryDate(r, "date", yesterday)
	if err != nil {
		writeError(w, 400, err.Error())
		return
	}
	pageSize := queryInt(r, "page_size", 50)
	page := queryInt(r, "page", 1)
	offset := (page - 1) * pageSize

	type assetRow struct {
		AssetName   string          `json:"asset_name"`
		AssetType   string          `json:"asset_type"`
		ClusterID   string          `json:"cluster_id"`
		ClusterName string          `json:"cluster_name"`
		Provider    string          `json:"provider"`
		UsdPerHour  float64         `json:"usd_per_hour"`
		ActiveHours float64         `json:"active_hours"`
		DailyCost   float64         `json:"daily_cost"`
		Metadata    json.RawMessage `json:"metadata"`
	}

	// Build dynamic WHERE
	where := `a.date = $1`
	args := []any{date}
	idx := 2
	if clusterID != "" {
		where += ` AND a.cluster_id = $` + itoa(idx)
		args = append(args, clusterID)
		idx++
	}
	if assetType != "" {
		where += ` AND a.asset_type = $` + itoa(idx)
		args = append(args, assetType)
		idx++
	}
	args = append(args, pageSize, offset)

	query := `
		SELECT a.asset_name, a.asset_type, a.cluster_id::text,
			COALESCE(c.name,''), COALESCE(ca.provider,''),
			COALESCE(a.usd_per_hour,0), COALESCE(a.active_hours,0), COALESCE(a.cost,0),
			COALESCE(a.metadata,'{}')
		FROM asset_daily_costs a
		JOIN clusters c ON c.id = a.cluster_id
		JOIN cloud_accounts ca ON ca.id = c.cloud_account_id
		WHERE ` + where + `
		ORDER BY a.cost DESC
		LIMIT $` + itoa(idx) + ` OFFSET $` + itoa(idx+1)

	rows, err := h.Pool.Query(ctx, query, args...)
	if err != nil {
		writeError(w, 500, err.Error())
		return
	}
	defer rows.Close()

	result := make([]assetRow, 0)
	for rows.Next() {
		var a assetRow
		if err := rows.Scan(&a.AssetName, &a.AssetType, &a.ClusterID, &a.ClusterName, &a.Provider,
			&a.UsdPerHour, &a.ActiveHours, &a.DailyCost, &a.Metadata); err != nil {
			writeError(w, 500, err.Error())
			return
		}
		result = append(result, a)
	}
	writeJSON(w, 200, map[string]any{
		"date": date.Format("2006-01-02"),
		"page": page, "page_size": pageSize,
		"data": result,
	})
}

func itoa(i int) string { return fmt.Sprintf("%d", i) }
