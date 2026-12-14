//go:build tui

package tui

import (
	"fmt"
	"strings"
	"time"

	"github.com/OverloadBlitz/cloudcent-cli/internal/api"
	"github.com/OverloadBlitz/cloudcent-cli/internal/config"
	"github.com/OverloadBlitz/cloudcent-cli/internal/db"
	"github.com/OverloadBlitz/cloudcent-cli/internal/tui/views"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
)

// ViewMode tracks which view is active.
type ViewMode int

const (
	ViewModeSetup ViewMode = iota // first run: no metadata downloaded yet
	ViewModePricing
	ViewModeHistory
	ViewModeSettings
)

// SetupState tracks the first-run metadata download.
type SetupState int

const (
	SetupStatePrompt  SetupState = iota
	SetupStateLoading            // downloading metadata
	SetupStateError
)

// ── Messages ─────────────────────────────────────────────────────────────────

type metadataReadyMsg struct{ err error }

type pricingResultMsg struct {
	resp *api.PricingAPIResponse
	err  error
}

type productsResultMsg struct {
	resp *api.ProductsResponse
	err  error
}

type facetsResultMsg struct {
	product string
	resp    *api.FacetsResponse
	err     error
}

type tickMsg struct{}

// ── App model ─────────────────────────────────────────────────────────────────

type App struct {
	version string
	width   int
	height  int

	viewMode   ViewMode
	setupState SetupState
	errorMsg   string

	client *api.Client
	db     *db.DB
	meta   *api.MetadataResponse
	// startupCmd is the product fetch NewApp starts, run by Init.
	startupCmd tea.Cmd

	pricingView  *views.PricingView
	historyView  *views.HistoryView
	settingsView *views.SettingsView

	// pending pricing cache params for saving to DB
	pendingCacheProducts []string
	pendingCacheRegions  []string
	pendingCacheAttrs    map[string]string
	pendingCachePrices   []string

	loadingFrame       int
	metadataRefreshMsg string
	refreshMsgFrames   int
}

func NewApp(version string) (*App, error) {
	client := api.New()

	database, _ := db.New() // non-fatal

	viewMode := ViewModeSetup
	if _, err := api.LoadMetadataFromFile(); err == nil {
		viewMode = ViewModePricing
	}

	// Start with sensible defaults; the real size arrives via WindowSizeMsg
	// on the first frame and updates every view immediately.
	app := &App{
		version:      version,
		client:       client,
		db:           database,
		viewMode:     viewMode,
		setupState:   SetupStatePrompt,
		pricingView:  views.NewPricingView(0, 0),
		historyView:  views.NewHistoryView(0, 0),
		settingsView: views.NewSettingsView(0, 0),
	}

	if viewMode == ViewModePricing {
		app.startupCmd = app.loadMetadataIntoView()
	}
	return app, nil
}

// loadMetadataIntoView reads the downloaded metadata and asks the API for the product list; the
// builder's suggestions appear once that arrives. Call it on the App that is kept: Init's receiver is a copy.
func (a *App) loadMetadataIntoView() tea.Cmd {
	meta, err := api.LoadMetadataFromFile()
	if err != nil {
		return nil
	}
	a.meta = meta
	return fetchProductsCmd(a.client)
}

// facetsCmd fetches the facets of newly selected products, for their region and attribute suggestions.
func (a App) facetsCmd() tea.Cmd {
	var cmds []tea.Cmd
	for _, name := range a.pricingView.FacetsNeeded() {
		cmds = append(cmds, fetchFacetsCmd(a.client, name))
	}
	return tea.Batch(cmds...)
}

// Init implements tea.Model.
func (a App) Init() tea.Cmd {
	return tea.Batch(tickCmd(), a.startupCmd)
}

func tickCmd() tea.Cmd {
	return tea.Tick(100*time.Millisecond, func(t time.Time) tea.Msg {
		return tickMsg{}
	})
}

// Update implements tea.Model.
func (a App) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		a.width = msg.Width
		a.height = msg.Height
		a.pricingView.Width = msg.Width
		a.pricingView.Height = msg.Height
		a.historyView.Width = msg.Width
		a.historyView.Height = msg.Height
		a.settingsView.Width = msg.Width
		a.settingsView.Height = msg.Height

	case tickMsg:
		a.loadingFrame = (a.loadingFrame + 1) % 8
		if a.refreshMsgFrames > 0 {
			a.refreshMsgFrames--
			if a.refreshMsgFrames == 0 {
				a.metadataRefreshMsg = ""
			}
		}
		return a, tickCmd()

	case tea.KeyMsg:
		return a.handleKey(msg)

	case metadataReadyMsg:
		if msg.err != nil {
			if a.viewMode == ViewModeSetup {
				a.errorMsg = msg.err.Error()
				a.setupState = SetupStateError
			} else {
				a.metadataRefreshMsg = "Refresh Error: " + msg.err.Error()
				a.refreshMsgFrames = 120
				a.setupState = SetupStatePrompt
			}
			return a, nil
		}
		cmd := a.loadMetadataIntoView()
		if a.viewMode == ViewModeSetup {
			a.viewMode = ViewModePricing
			a.setupState = SetupStatePrompt
		} else {
			a.metadataRefreshMsg = "Refresh Succeeded"
			a.refreshMsgFrames = 40
			a.setupState = SetupStatePrompt
		}
		return a, cmd

	case productsResultMsg:
		if msg.err != nil {
			a.pricingView.ErrorMessage = "Could not load products: " + msg.err.Error()
			return a, nil
		}
		a.pricingView.Options = views.NewPricingOptions(a.meta, msg.resp)
		a.pricingView.UpdateSuggestions()
		return a, a.facetsCmd()

	case facetsResultMsg:
		if a.pricingView.Options == nil {
			return a, nil
		}
		if msg.err != nil {
			a.pricingView.Options.FacetsFailed(msg.product)
			a.pricingView.ErrorMessage = "Could not load filters for " + msg.product + ": " + msg.err.Error()
			return a, nil
		}
		a.pricingView.Options.AddFacets(msg.resp)
		a.pricingView.UpdateSuggestions()

	case pricingResultMsg:
		a.pricingView.Loading = false
		if msg.err != nil {
			a.pricingView.ErrorMessage = msg.err.Error()
			return a, nil
		}
		a.pricingView.Items = views.ConvertResponse(msg.resp)
		a.pricingView.FilteredItems = append([]views.PricingDisplayItem{}, a.pricingView.Items...)
		a.pricingView.Selected = 0
		a.pricingView.HScrollOffset = 0
		a.pricingView.ResultsPage = 0
		a.pricingView.ErrorMessage = ""
		if len(a.pricingView.FilteredItems) > 0 {
			a.pricingView.ActiveSection = views.PricingSectionResults
		}

		// Save to cache and history
		if a.db != nil && len(a.pendingCacheProducts) > 0 {
			cacheKey := db.MakeCacheKey(nil, a.pendingCacheRegions, nil, a.pendingCacheProducts, a.pendingCacheAttrs, a.pendingCachePrices)
			a.db.SetCache(cacheKey, msg.resp)
			attrList := make([]string, 0, len(a.pendingCacheAttrs))
			for k, v := range a.pendingCacheAttrs {
				attrList = append(attrList, k+"="+v)
			}
			a.db.AddHistory(nil, a.pendingCacheRegions, nil, a.pendingCacheProducts, attrList, a.pendingCachePrices,
				int64(len(a.pricingView.Items)), cacheKey)
			a.historyView.History, _ = a.db.GetHistory(100)
		}
	}
	return a, nil
}

func (a App) handleKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	key := msg.String()

	if a.viewMode == ViewModeSetup {
		return a.handleSetupKey(key)
	}

	// F3: refresh metadata from any view
	if key == "f3" {
		if a.setupState != SetupStateLoading {
			a.setupState = SetupStateLoading
			a.loadingFrame = 0
			a.metadataRefreshMsg = "Refreshing metadata..."
			a.refreshMsgFrames = 60
			return a, downloadMetadataCmd(a.client)
		}
		return a, nil
	}

	switch a.viewMode {
	case ViewModePricing:
		event := a.pricingView.HandleKey(key)
		m, cmd := a.handlePricingEvent(event)
		return m, tea.Batch(cmd, a.facetsCmd())
	case ViewModeHistory:
		event, idx := a.historyView.HandleKey(key)
		m, cmd := a.handleHistoryEvent(event, idx)
		return m, tea.Batch(cmd, a.facetsCmd())
	case ViewModeSettings:
		event := a.settingsView.HandleKey(key)
		return a.handleSettingsEvent(event)
	}
	return a, nil
}

func (a App) handleSetupKey(key string) (tea.Model, tea.Cmd) {
	switch a.setupState {
	case SetupStatePrompt:
		switch key {
		case "enter":
			a.setupState = SetupStateLoading
			a.loadingFrame = 0
			return a, downloadMetadataCmd(a.client)
		case "esc", "ctrl+c", "q":
			return a, tea.Quit
		}
	case SetupStateLoading:
		if key == "esc" || key == "ctrl+c" {
			return a, tea.Quit
		}
	case SetupStateError:
		switch key {
		case "enter":
			a.setupState = SetupStatePrompt
			a.errorMsg = ""
		case "esc", "ctrl+c":
			return a, tea.Quit
		}
	}
	return a, nil
}

func (a App) handlePricingEvent(event views.PricingEvent) (tea.Model, tea.Cmd) {
	switch event {
	case views.PricingEventQuit:
		return a, tea.Quit
	case views.PricingEventNextView:
		a.switchViewNext()
	case views.PricingEventPrevView:
		a.switchViewPrev()
	case views.PricingEventSubmitQuery:
		return a.submitPricingQuery()
	}
	return a, nil
}

func (a App) handleHistoryEvent(event views.HistoryEvent, idx int) (tea.Model, tea.Cmd) {
	switch event {
	case views.HistoryEventQuit:
		return a, tea.Quit
	case views.HistoryEventNextView:
		a.switchViewNext()
	case views.HistoryEventPrevView:
		a.switchViewPrev()
	case views.HistoryEventClearAll:
		if a.db != nil {
			a.db.ClearAll()
			a.historyView.History, _ = a.db.GetHistory(100)
			a.historyView.SelectedResults = nil
		}
	case views.HistoryEventOpenInPricing:
		if idx < len(a.historyView.History) {
			h := a.historyView.History[idx]
			a.pricingView.CommandBuilder.ProductTags = splitNonEmpty(h.ProductFamilies, ",")
			a.pricingView.CommandBuilder.RegionTags = splitNonEmpty(h.Regions, ",")
			a.pricingView.CommandBuilder.AttributeTags = splitNonEmpty(h.Attributes, ",")
			a.pricingView.CommandBuilder.PriceTags = splitNonEmpty(h.Prices, ",")
			a.viewMode = ViewModePricing
			a.pricingView.ActiveSection = views.PricingSectionCommand

			// Try cache first
			if a.db != nil {
				if cached, _ := a.db.GetCache(h.CacheKey); cached != nil {
					a.pricingView.Items = views.ConvertResponse(cached)
					a.pricingView.FilteredItems = append([]views.PricingDisplayItem{}, a.pricingView.Items...)
					a.pricingView.Selected = 0
					a.pricingView.Loading = false
					if len(a.pricingView.FilteredItems) > 0 {
						a.pricingView.ActiveSection = views.PricingSectionResults
					}
					return a, nil
				}
			}
			return a.submitPricingQuery()
		}
	case views.HistoryEventNone:
		// Update preview for selected history item
		if a.db != nil && idx < len(a.historyView.History) {
			h := a.historyView.History[a.historyView.Selected]
			if cached, _ := a.db.GetCache(h.CacheKey); cached != nil {
				a.historyView.SelectedResults = views.ConvertResponse(cached)
			} else {
				a.historyView.SelectedResults = nil
			}
		}
	}
	return a, nil
}

func (a App) handleSettingsEvent(event views.SettingsEvent) (tea.Model, tea.Cmd) {
	switch event {
	case views.SettingsEventQuit:
		return a, tea.Quit
	case views.SettingsEventNextView:
		a.switchViewNext()
	case views.SettingsEventPrevView:
		a.switchViewPrev()
	}
	return a, nil
}

func (a *App) switchViewNext() {
	switch a.viewMode {
	case ViewModePricing:
		a.viewMode = ViewModeHistory
		a.historyView.ActiveSection = views.HistorySectionHeader
		if a.db != nil {
			a.historyView.History, _ = a.db.GetHistory(100)
		}
	case ViewModeHistory:
		a.viewMode = ViewModeSettings
		a.settingsView.ActiveSection = views.SettingsSectionHeader
	case ViewModeSettings:
		a.viewMode = ViewModePricing
		a.pricingView.ActiveSection = views.PricingSectionHeader
	}
}

func (a *App) switchViewPrev() {
	switch a.viewMode {
	case ViewModePricing:
		a.viewMode = ViewModeSettings
		a.settingsView.ActiveSection = views.SettingsSectionHeader
	case ViewModeHistory:
		a.viewMode = ViewModePricing
		a.pricingView.ActiveSection = views.PricingSectionHeader
	case ViewModeSettings:
		a.viewMode = ViewModeHistory
		a.historyView.ActiveSection = views.HistorySectionHeader
		if a.db != nil {
			a.historyView.History, _ = a.db.GetHistory(100)
		}
	}
}

func (a App) submitPricingQuery() (tea.Model, tea.Cmd) {
	if a.pricingView.Loading {
		return a, nil
	}
	params, err := a.pricingView.SearchParams()
	if err != nil {
		a.pricingView.ErrorMessage = err.Error()
		return a, nil
	}
	b := &a.pricingView.CommandBuilder
	products := append([]string{}, b.ProductTags...)
	regions := append([]string{}, b.RegionTags...)
	prices := append([]string{}, b.PriceTags...)
	attrsMap := map[string]string{}
	for _, tag := range b.AttributeTags {
		if k, v, ok := strings.Cut(tag, "="); ok {
			attrsMap[k] = v
		}
	}

	a.pendingCacheProducts = products
	a.pendingCacheRegions = regions
	a.pendingCacheAttrs = attrsMap
	a.pendingCachePrices = prices
	a.pricingView.Loading = true
	a.pricingView.ErrorMessage = ""

	return a, fetchPricingCmd(a.client, params)
}

// View implements tea.Model.
func (a App) View() string {
	if a.width == 0 {
		return "Loading..."
	}

	// Reserve 1 line for the status bar when a refresh message is active so
	// that sub-views don't render into space that will be taken by the status.
	statusLines := 0
	if a.metadataRefreshMsg != "" {
		statusLines = 1
	}

	// Temporarily adjust the height passed to sub-views so they leave room
	// for the status line.
	effectiveHeight := a.height - statusLines

	var content string
	switch a.viewMode {
	case ViewModeSetup:
		content = a.renderSetup()
	case ViewModePricing:
		a.pricingView.Height = effectiveHeight
		content = a.pricingView.Render(true, a.version)
	case ViewModeHistory:
		a.historyView.Height = effectiveHeight
		cacheCount, cacheBytes := 0, 0
		cachePath, _ := config.DBPath()
		if a.db != nil {
			cacheCount, cacheBytes, _ = a.db.GetCacheStats()
		}
		content = a.historyView.Render(true, cacheCount, cacheBytes, cachePath, a.version)
	case ViewModeSettings:
		a.settingsView.Height = effectiveHeight
		dataDir, _ := config.Dir()
		content = a.settingsView.Render(true, api.APIBaseURL, dataDir, a.version)
	}

	if a.metadataRefreshMsg != "" {
		color := lipgloss.Color("6")
		if strings.Contains(a.metadataRefreshMsg, "Error") {
			color = lipgloss.Color("1")
		} else if strings.Contains(a.metadataRefreshMsg, "Succeeded") {
			color = lipgloss.Color("2")
		}
		status := lipgloss.NewStyle().Foreground(color).Bold(true).Render(" ● " + a.metadataRefreshMsg)
		content += "\n" + status
	}

	// Ensure the output fills the entire terminal so there is no blank space.
	return lipgloss.Place(a.width, a.height, lipgloss.Left, lipgloss.Top, content)
}

func (a App) renderSetup() string {
	spinners := []string{"⠋", "⠙", "⠹", "⠸", "⠼", "⠴", "⠦", "⠧"}
	spinner := spinners[a.loadingFrame%len(spinners)]

	var content string
	switch a.setupState {
	case SetupStatePrompt:
		content = lipgloss.NewStyle().Foreground(lipgloss.Color("7")).Render(
			fmt.Sprintf("\nWelcome! CloudCent needs its pricing metadata first.\n\nPress %s to download it...\n(Or press %s to quit)",
				lipgloss.NewStyle().Foreground(lipgloss.Color("3")).Bold(true).Render("Enter"),
				lipgloss.NewStyle().Foreground(lipgloss.Color("1")).Render("Esc"),
			))
	case SetupStateLoading:
		content = lipgloss.NewStyle().Foreground(lipgloss.Color("6")).Bold(true).Render(
			fmt.Sprintf("\n%s  Loading metadata...\n\nPlease wait while we download pricing data.",
				spinner))
	case SetupStateError:
		content = fmt.Sprintf("\n%s\n\n%s\n\nPress %s to retry or %s to quit",
			lipgloss.NewStyle().Foreground(lipgloss.Color("1")).Bold(true).Render("[ERROR] Metadata Download Failed"),
			lipgloss.NewStyle().Foreground(lipgloss.Color("7")).Render(a.errorMsg),
			lipgloss.NewStyle().Foreground(lipgloss.Color("3")).Bold(true).Render("Enter"),
			lipgloss.NewStyle().Foreground(lipgloss.Color("1")).Render("Esc"),
		)
	}

	title := fmt.Sprintf(" CloudCent CLI v%s ", a.version)
	box := lipgloss.NewStyle().
		Border(lipgloss.RoundedBorder()).
		BorderForeground(lipgloss.Color("6")).
		Align(lipgloss.Center).
		Width(60).
		Render(title + content)
	return lipgloss.Place(a.width, a.height, lipgloss.Center, lipgloss.Center, box)
}

// ── Commands (async) ──────────────────────────────────────────────────────────

func downloadMetadataCmd(client *api.Client) tea.Cmd {
	return func() tea.Msg {
		err := client.DownloadMetadataGz()
		return metadataReadyMsg{err: err}
	}
}

func fetchPricingCmd(client *api.Client, params api.SearchParams) tea.Cmd {
	return func() tea.Msg {
		resp, err := client.SearchPricing(params)
		if err != nil {
			return pricingResultMsg{err: err}
		}
		return pricingResultMsg{resp: resp.AsPricingResponse()}
	}
}

func fetchProductsCmd(client *api.Client) tea.Cmd {
	return func() tea.Msg {
		resp, err := client.FetchProducts()
		return productsResultMsg{resp: resp, err: err}
	}
}

func fetchFacetsCmd(client *api.Client, product string) tea.Cmd {
	return func() tea.Msg {
		resp, err := client.FetchFacets(product)
		return facetsResultMsg{product: product, resp: resp, err: err}
	}
}

// ── Helpers ───────────────────────────────────────────────────────────────────

func splitNonEmpty(s, sep string) []string {
	parts := strings.Split(s, sep)
	var out []string
	for _, p := range parts {
		if p != "" {
			out = append(out, p)
		}
	}
	return out
}
