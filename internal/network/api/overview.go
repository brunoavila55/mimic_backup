package httpapi

import (
	"net/http"
	"net/netip"
	"sort"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"

	"mimic/internal/network/store"
)

const (
	staleBackupAge  = 30 * 24 * time.Hour
	maxStaleBackups = 10
)

type overviewPathHopJSON struct {
	Device        deviceRefJSON `json:"device"`
	Reading       string        `json:"reading"`
	WorstSeverity *string       `json:"worst_severity"`
}

type overviewPathJSON struct {
	ID            int64                 `json:"id"`
	Name          string                `json:"name"`
	Kind          string                `json:"kind"`
	Hops          []overviewPathHopJSON `json:"hops"`
	WorstSeverity *string               `json:"worst_severity"`
	OpenFindings  int32                 `json:"open_findings"`
	Unread        int                   `json:"unread"`
}

type overviewReadingJSON struct {
	Total               int `json:"total"`
	Lido                int `json:"lido"`
	Parcial             int `json:"parcial"`
	Lendo               int `json:"lendo"`
	Pendente            int `json:"pendente"`
	AguardandoLiberacao int `json:"aguardando_liberacao"`
	SemBackup           int `json:"sem_backup"`
}

type overviewSiteJSON struct {
	ID            *int64  `json:"id"`
	Name          string  `json:"name"`
	DeviceCount   int     `json:"device_count"`
	AffectedCount int     `json:"affected_count"`
	WorstSeverity *string `json:"worst_severity"`
}

type staleBackupJSON struct {
	Device       deviceRefJSON `json:"device"`
	LastBackupAt time.Time     `json:"last_backup_at"`
}

type onboardingJSON struct {
	HasBackups     bool `json:"has_backups"`
	HasPrimaryPath bool `json:"has_primary_path"`
	MCPConnected   bool `json:"mcp_connected"`
	HasFindings    bool `json:"has_findings"`
}

type overviewJSON struct {
	Attention    []findingJSON       `json:"attention"`
	Counts       severityCountsJSON  `json:"counts"`
	Paths        []overviewPathJSON  `json:"paths"`
	Reading      overviewReadingJSON `json:"reading"`
	Sites        []overviewSiteJSON  `json:"sites"`
	StaleBackups []staleBackupJSON   `json:"stale_backups"`
	StaleTotal   int                 `json:"stale_total"`
	Onboarding   onboardingJSON      `json:"onboarding"`
	OpenCases    int32               `json:"open_cases"`
}

type searchDeviceJSON struct {
	deviceRefJSON
	Match string `json:"match"`
}

type searchItemJSON struct {
	Device    deviceRefJSON `json:"device"`
	Kind      string        `json:"kind"`
	Name      string        `json:"name"`
	LineStart int32         `json:"line_start"`
}

type searchFindingJSON struct {
	ID       int64  `json:"id"`
	Title    string `json:"title"`
	Severity string `json:"severity"`
	Status   string `json:"status"`
}

type searchPathJSON struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
	Kind string `json:"kind"`
}

type searchJSON struct {
	Devices  []searchDeviceJSON  `json:"devices"`
	Items    []searchItemJSON    `json:"items"`
	Findings []searchFindingJSON `json:"findings"`
	Paths    []searchPathJSON    `json:"paths"`
}

// overviewRoutes registers the overview screen and the global search. See docs/api.md.
func (s *Server) overviewRoutes(r chi.Router) {
	r.Get("/overview", s.getOverview)
	r.Get("/search", s.search)
	r.Get("/search/config", s.searchConfig)
}

func worseSeverity(a, b *string) *string {
	if a == nil {
		return b
	}
	if b == nil {
		return a
	}
	if severityRank(*b) < severityRank(*a) {
		return b
	}
	return a
}

func (s *Server) getOverview(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()

	attentionRows, err := s.Q.ListOverviewAttention(ctx)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	attIDs := make([]int64, len(attentionRows))
	for i, row := range attentionRows {
		attIDs[i] = row.ID
	}
	attDevs, attSites, err := s.attachFindingDevices(ctx, attIDs)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	attention := make([]findingJSON, 0, len(attentionRows))
	for _, row := range attentionRows {
		devs := attDevs[row.ID]
		if devs == nil {
			devs = []deviceRefJSON{}
		}
		sites := attSites[row.ID]
		if sites == nil {
			sites = []string{}
		}
		attention = append(attention, findingJSON{
			ID:         row.ID,
			Title:      row.Title,
			Severity:   row.Severity,
			Category:   row.Category,
			Confidence: row.Confidence,
			Status:     row.Status,
			AccessRisk: row.AccessRisk,
			Devices:    devs,
			SiteNames:  sites,
			CreatedAt:  row.CreatedAt,
			UpdatedAt:  row.UpdatedAt,
		})
	}

	openCounts, err := s.Q.CountOpenFindingsBySeverity(ctx)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	var counts severityCountsJSON
	for _, c := range openCounts {
		switch c.Severity {
		case "critica":
			counts.Critica = c.Total
		case "alta":
			counts.Alta = c.Total
		case "media":
			counts.Media = c.Total
		case "baixa":
			counts.Baixa = c.Total
		case "info":
			counts.Info = c.Total
		}
	}

	devRows, err := s.Q.ListDevices(ctx, store.ListDevicesParams{})
	if err != nil {
		s.fail(w, r, err)
		return
	}
	pathRows, err := s.Q.ListPaths(ctx)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	hopRows, err := s.Q.ListAllPathHops(ctx)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	pathFindingRows, err := s.Q.ListOpenFindingsByPath(ctx)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	siteRows, err := s.Q.ListSitesBrief(ctx)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	openCases, err := s.Q.CountOpenCases(ctx)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	onboard, err := s.Q.GetOnboardingState(ctx)
	if err != nil {
		s.fail(w, r, err)
		return
	}

	// Index enriched devices, compute reading summary, sites summary, and stale backups.
	devByID := make(map[int64]deviceJSON, len(devRows))
	var reading overviewReadingJSON
	siteAgg := make(map[int64]*overviewSiteJSON, len(siteRows))
	for _, sr := range siteRows {
		id := sr.ID
		siteAgg[id] = &overviewSiteJSON{ID: &id, Name: sr.Name}
	}
	var noSite *overviewSiteJSON

	staleCutoff := time.Now().Add(-staleBackupAge)
	staleAll := make([]staleBackupJSON, 0)

	devices := make([]deviceJSON, len(devRows))
	refs := make([]*deviceJSON, len(devRows))
	for i, row := range devRows {
		devices[i] = toDeviceJSON(row)
		refs[i] = &devices[i]
	}
	if err := s.withCollection(ctx, nil, refs...); err != nil {
		s.fail(w, r, err)
		return
	}
	for _, d := range devices {
		devByID[d.ID] = d

		if d.Reading != "oculto" { // not work for the AI
			reading.Total++
		}
		switch d.Reading {
		case "oculto":
		case "lido":
			reading.Lido++
		case "parcial":
			reading.Parcial++
		case "lendo":
			reading.Lendo++
		case "pendente":
			reading.Pendente++
		case "aguardando_liberacao":
			reading.AguardandoLiberacao++
		default:
			reading.SemBackup++
		}

		var sg *overviewSiteJSON
		if d.SiteID != nil {
			sg = siteAgg[*d.SiteID]
		} else {
			if noSite == nil {
				noSite = &overviewSiteJSON{ID: nil, Name: "Sem local"}
			}
			sg = noSite
		}
		if sg != nil {
			sg.DeviceCount++
			if d.OpenFindings > 0 {
				sg.AffectedCount++
			}
			sg.WorstSeverity = worseSeverity(sg.WorstSeverity, d.WorstSeverity)
		}

		if d.LastBackupAt != nil && d.LastBackupAt.Before(staleCutoff) {
			staleAll = append(staleAll, staleBackupJSON{
				Device:       deviceRefJSON{ID: d.ID, Name: d.Name, Role: d.Role, Vendor: d.Vendor},
				LastBackupAt: *d.LastBackupAt,
			})
		}
	}

	sort.Slice(staleAll, func(i, j int) bool {
		if !staleAll[i].LastBackupAt.Equal(staleAll[j].LastBackupAt) {
			return staleAll[i].LastBackupAt.Before(staleAll[j].LastBackupAt)
		}
		return staleAll[i].Device.ID < staleAll[j].Device.ID
	})
	staleTotal := len(staleAll)
	staleBackups := staleAll
	if len(staleBackups) > maxStaleBackups {
		staleBackups = staleBackups[:maxStaleBackups]
	}

	sites := make([]overviewSiteJSON, 0, len(siteAgg)+1)
	for _, sg := range siteAgg {
		sites = append(sites, *sg)
	}
	if noSite != nil {
		sites = append(sites, *noSite)
	}
	sort.Slice(sites, func(i, j int) bool {
		ri, rj := 99, 99
		if sites[i].WorstSeverity != nil {
			ri = severityRank(*sites[i].WorstSeverity)
		}
		if sites[j].WorstSeverity != nil {
			rj = severityRank(*sites[j].WorstSeverity)
		}
		if ri != rj {
			return ri < rj
		}
		if sites[i].AffectedCount != sites[j].AffectedCount {
			return sites[i].AffectedCount > sites[j].AffectedCount
		}
		return strings.ToLower(sites[i].Name) < strings.ToLower(sites[j].Name)
	})

	// Build overview paths.
	hopsByPath := make(map[int64][]store.ListAllPathHopsRow, len(pathRows))
	for _, h := range hopRows {
		hopsByPath[h.PathID] = append(hopsByPath[h.PathID], h)
	}
	pfByPath := make(map[int64]store.ListOpenFindingsByPathRow, len(pathFindingRows))
	for _, pf := range pathFindingRows {
		pfByPath[pf.PathID] = pf
	}

	paths := make([]overviewPathJSON, 0, len(pathRows))
	for _, p := range pathRows {
		pHops := hopsByPath[p.ID]
		outHops := make([]overviewPathHopJSON, 0, len(pHops))
		seenDev := make(map[int64]struct{}, len(pHops))
		unread := 0
		for _, h := range pHops {
			d := devByID[h.DeviceID]
			outHops = append(outHops, overviewPathHopJSON{
				Device:        deviceRefJSON{ID: h.DeviceID, Name: h.DeviceName, Role: h.DeviceRole, Vendor: h.DeviceVendor},
				Reading:       d.Reading,
				WorstSeverity: d.WorstSeverity,
			})
			if _, seen := seenDev[h.DeviceID]; !seen {
				seenDev[h.DeviceID] = struct{}{}
				if d.Reading != "lido" {
					unread++
				}
			}
		}
		pf := pfByPath[p.ID]
		paths = append(paths, overviewPathJSON{
			ID:            p.ID,
			Name:          p.Name,
			Kind:          p.Kind,
			Hops:          outHops,
			WorstSeverity: severityFromRank(pf.WorstRank),
			OpenFindings:  pf.OpenFindings,
			Unread:        unread,
		})
	}

	writeJSON(w, http.StatusOK, overviewJSON{
		Attention:    attention,
		Counts:       counts,
		Paths:        paths,
		Reading:      reading,
		Sites:        sites,
		StaleBackups: staleBackups,
		StaleTotal:   staleTotal,
		OpenCases:    openCases,
		Onboarding: onboardingJSON{
			HasBackups:     onboard.HasBackups,
			HasPrimaryPath: onboard.HasPrimaryPath,
			MCPConnected:   onboard.McpConnected,
			HasFindings:    onboard.HasFindings,
		},
	})
}

func parseSearchIP(q string) *string {
	if addr, err := netip.ParseAddr(q); err == nil {
		s := addr.Unmap().String()
		return &s
	}
	if pfx, err := netip.ParsePrefix(q); err == nil {
		s := netip.PrefixFrom(pfx.Addr().Unmap(), pfx.Bits()).String()
		return &s
	}
	return nil
}

func deviceMatchField(d store.SearchDevicesRow, lowerQ string) string {
	switch {
	case strings.Contains(strings.ToLower(d.Name), lowerQ):
		return d.Name
	case strings.Contains(strings.ToLower(d.Hostname), lowerQ):
		return d.Hostname
	case strings.Contains(strings.ToLower(d.Serial), lowerQ):
		return d.Serial
	case strings.Contains(strings.ToLower(d.Ip), lowerQ):
		return d.Ip
	default:
		return d.Model
	}
}

func (s *Server) search(w http.ResponseWriter, r *http.Request) {
	q := strings.TrimSpace(r.URL.Query().Get("q"))
	if q == "" {
		writeJSON(w, http.StatusOK, searchJSON{
			Devices:  []searchDeviceJSON{},
			Items:    []searchItemJSON{},
			Findings: []searchFindingJSON{},
			Paths:    []searchPathJSON{},
		})
		return
	}

	ctx := r.Context()
	pat := likePattern(q)
	lowerQ := strings.ToLower(q)

	devRows, err := s.Q.SearchDevices(ctx, pat)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	invRows, err := s.Q.SearchInventory(ctx, store.SearchInventoryParams{
		Pattern: pat,
		IpQuery: parseSearchIP(q),
	})
	if err != nil {
		s.fail(w, r, err)
		return
	}
	findingRows, err := s.Q.SearchFindings(ctx, pat)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	pathRows, err := s.Q.SearchPaths(ctx, pat)
	if err != nil {
		s.fail(w, r, err)
		return
	}

	devices := make([]searchDeviceJSON, 0, len(devRows))
	for _, d := range devRows {
		devices = append(devices, searchDeviceJSON{
			deviceRefJSON: deviceRefJSON{ID: d.ID, Name: d.Name, Role: d.Role, Vendor: d.Vendor},
			Match:         deviceMatchField(d, lowerQ),
		})
	}
	items := make([]searchItemJSON, 0, len(invRows))
	for _, it := range invRows {
		items = append(items, searchItemJSON{
			Device:    deviceRefJSON{ID: it.DeviceID, Name: it.DeviceName, Role: it.DeviceRole, Vendor: it.DeviceVendor},
			Kind:      it.Kind,
			Name:      it.Name,
			LineStart: it.LineStart,
		})
	}
	findings := make([]searchFindingJSON, 0, len(findingRows))
	for _, f := range findingRows {
		findings = append(findings, searchFindingJSON{
			ID:       f.ID,
			Title:    f.Title,
			Severity: f.Severity,
			Status:   f.Status,
		})
	}
	paths := make([]searchPathJSON, 0, len(pathRows))
	for _, p := range pathRows {
		paths = append(paths, searchPathJSON{
			ID:   p.ID,
			Name: p.Name,
			Kind: p.Kind,
		})
	}

	writeJSON(w, http.StatusOK, searchJSON{
		Devices:  devices,
		Items:    items,
		Findings: findings,
		Paths:    paths,
	})
}
