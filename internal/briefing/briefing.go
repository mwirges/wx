// Package briefing fetches and parses NWS WFO Area Forecast Discussions (AFD)
// and Hazardous Weather Outlooks (HWO) from api.weather.gov.
package briefing

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/mwirges/wx/internal/cache"
	"github.com/mwirges/wx/internal/models"
)

const (
	defaultBaseURL = "https://api.weather.gov"
	userAgent      = "wx/1.0 (github.com/mwirges/wx)"
	maxBodyBytes   = 2 << 20 // 2 MiB cap for NWS text products
	cwaCacheTTL    = 24 * time.Hour
	afdCacheTTL    = 15 * time.Minute
	hwoCacheTTL    = 30 * time.Minute
)

// Options controls which WFO briefing products are fetched.
type Options struct {
	IncludeAFD bool
	IncludeHWO bool
	IncludeRaw bool
}

// Client queries NWS api.weather.gov for WFO AFD and HWO products.
type Client struct {
	baseURL    string
	httpClient *http.Client
}

// NewClient returns a briefing Client. If baseURL is empty, api.weather.gov is used.
func NewClient(baseURL string) *Client {
	if baseURL == "" {
		baseURL = defaultBaseURL
	}
	return &Client{
		baseURL: strings.TrimRight(baseURL, "/"),
		httpClient: &http.Client{
			Timeout: 15 * time.Second,
		},
	}
}

var defaultClient = NewClient("")

// Fetch retrieves WFO AFD and HWO products for the given coordinates.
func Fetch(ctx context.Context, lat, lon float64, locName string, ch *cache.Cache, opts Options) (*models.BriefingPayload, error) {
	return defaultClient.Fetch(ctx, lat, lon, locName, ch, opts)
}

type pointsResp struct {
	Properties struct {
		CWA    string `json:"cwa"`
		GridID string `json:"gridId"`
	} `json:"properties"`
}

type productListResp struct {
	Graph []productListItem `json:"@graph"`
}

type productListItem struct {
	ID            string    `json:"id"`
	IssuanceTime  time.Time `json:"issuanceTime"`
	IssuingOffice string    `json:"issuingOffice"`
	ProductCode   string    `json:"productCode"`
	ProductName   string    `json:"productName"`
}

type productDetailResp struct {
	ID            string    `json:"id"`
	IssuanceTime  time.Time `json:"issuanceTime"`
	IssuingOffice string    `json:"issuingOffice"`
	ProductCode   string    `json:"productCode"`
	ProductName   string    `json:"productName"`
	ProductText   string    `json:"productText"`
}

// Fetch retrieves WFO AFD and/or HWO products for the given coordinates.
func (cl *Client) Fetch(ctx context.Context, lat, lon float64, locName string, ch *cache.Cache, opts Options) (*models.BriefingPayload, error) {
	if !opts.IncludeAFD && !opts.IncludeHWO {
		opts.IncludeAFD = true
		opts.IncludeHWO = true
	}

	cwa, err := cl.lookupCWA(ctx, lat, lon, ch)
	if err != nil {
		return nil, err
	}

	payload := &models.BriefingPayload{
		Location:  locName,
		Latitude:  lat,
		Longitude: lon,
		WFO:       cwa,
		FetchedAt: time.Now().UTC(),
	}

	var (
		wg     sync.WaitGroup
		afdRes *models.AFDReport
		hwoRes *models.HWOReport
		afdErr error
		hwoErr error
	)

	if opts.IncludeAFD {
		wg.Add(1)
		go func() {
			defer wg.Done()
			afdRes, afdErr = cl.fetchAFD(ctx, cwa, ch, opts.IncludeRaw)
		}()
	}
	if opts.IncludeHWO {
		wg.Add(1)
		go func() {
			defer wg.Done()
			hwoRes, hwoErr = cl.fetchHWO(ctx, cwa, ch, opts.IncludeRaw)
		}()
	}
	wg.Wait()

	payload.AFD = afdRes
	payload.HWO = hwoRes
	if afdErr != nil {
		payload.Warnings = append(payload.Warnings, fmt.Sprintf("AFD unavailable: %v", afdErr))
	}
	if hwoErr != nil {
		payload.Warnings = append(payload.Warnings, fmt.Sprintf("HWO unavailable: %v", hwoErr))
	}

	if payload.AFD == nil && payload.HWO == nil {
		if afdErr != nil {
			return nil, fmt.Errorf("briefing (%s): %w", cwa, afdErr)
		}
		if hwoErr != nil {
			return nil, fmt.Errorf("briefing (%s): %w", cwa, hwoErr)
		}
		return nil, fmt.Errorf("briefing (%s): no products available", cwa)
	}

	return payload, nil
}

func (cl *Client) lookupCWA(ctx context.Context, lat, lon float64, ch *cache.Cache) (string, error) {
	cacheKey := fmt.Sprintf("briefing:cwa:%.4f,%.4f", lat, lon)
	var cached string
	if ch != nil && ch.Get(cacheKey, &cached) && cached != "" {
		return cached, nil
	}

	url := fmt.Sprintf("%s/points/%.4f,%.4f", cl.baseURL, lat, lon)
	var pts pointsResp
	if err := cl.getJSON(ctx, url, &pts); err != nil {
		return "", fmt.Errorf("briefing: points lookup: %w", err)
	}
	cwa := strings.ToUpper(strings.TrimSpace(pts.Properties.CWA))
	if cwa == "" {
		cwa = strings.ToUpper(strings.TrimSpace(pts.Properties.GridID))
	}
	if cwa == "" {
		return "", fmt.Errorf("briefing: no WFO/CWA for %.4f,%.4f (outside NWS coverage)", lat, lon)
	}
	if ch != nil {
		_ = ch.Set(cacheKey, cwa, cwaCacheTTL)
	}
	return cwa, nil
}

func (cl *Client) fetchAFD(ctx context.Context, cwa string, ch *cache.Cache, includeRaw bool) (*models.AFDReport, error) {
	cacheKey := fmt.Sprintf("briefing:afd:%s", cwa)
	var cached models.AFDReport
	if ch != nil && ch.Get(cacheKey, &cached) {
		if !includeRaw {
			cached.RawText = ""
		}
		return &cached, nil
	}

	detail, err := cl.fetchLatestProduct(ctx, "AFD", cwa)
	if err != nil {
		return nil, err
	}
	report := ParseAFD(detail.ProductText, cwa, detail.ID, detail.IssuingOffice, detail.IssuanceTime)
	if ch != nil {
		_ = ch.Set(cacheKey, report, afdCacheTTL)
	}
	if !includeRaw {
		copyRep := *report
		copyRep.RawText = ""
		return &copyRep, nil
	}
	return report, nil
}

func (cl *Client) fetchHWO(ctx context.Context, cwa string, ch *cache.Cache, includeRaw bool) (*models.HWOReport, error) {
	cacheKey := fmt.Sprintf("briefing:hwo:%s", cwa)
	var cached models.HWOReport
	if ch != nil && ch.Get(cacheKey, &cached) {
		if !includeRaw {
			cached.RawText = ""
		}
		return &cached, nil
	}

	detail, err := cl.fetchLatestProduct(ctx, "HWO", cwa)
	if err != nil {
		return nil, err
	}
	report := ParseHWO(detail.ProductText, cwa, detail.ID, detail.IssuingOffice, detail.IssuanceTime)
	if ch != nil {
		_ = ch.Set(cacheKey, report, hwoCacheTTL)
	}
	if !includeRaw {
		copyRep := *report
		copyRep.RawText = ""
		return &copyRep, nil
	}
	return report, nil
}

func (cl *Client) fetchLatestProduct(ctx context.Context, productType, cwa string) (*productDetailResp, error) {
	listURL := fmt.Sprintf("%s/products/types/%s/locations/%s", cl.baseURL, productType, cwa)
	var list productListResp
	if err := cl.getJSON(ctx, listURL, &list); err != nil {
		return nil, err
	}
	if len(list.Graph) == 0 {
		return nil, fmt.Errorf("no %s products found for WFO %s", productType, cwa)
	}

	items := append([]productListItem(nil), list.Graph...)
	sort.SliceStable(items, func(i, j int) bool {
		return items[i].IssuanceTime.After(items[j].IssuanceTime)
	})
	latest := items[0]
	if strings.TrimSpace(latest.ID) == "" {
		return nil, fmt.Errorf("latest %s product for %s has empty ID", productType, cwa)
	}

	detailURL := fmt.Sprintf("%s/products/%s", cl.baseURL, latest.ID)
	var detail productDetailResp
	if err := cl.getJSON(ctx, detailURL, &detail); err != nil {
		return nil, err
	}
	if detail.IssuanceTime.IsZero() {
		detail.IssuanceTime = latest.IssuanceTime
	}
	if detail.IssuingOffice == "" {
		detail.IssuingOffice = latest.IssuingOffice
	}
	return &detail, nil
}

func (cl *Client) getJSON(ctx context.Context, url string, v any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return fmt.Errorf("build request: %w", err)
	}
	req.Header.Set("User-Agent", userAgent)
	req.Header.Set("Accept", "application/ld+json, application/json")

	resp, err := cl.httpClient.Do(req)
	if err != nil {
		return fmt.Errorf("request: %w", err)
	}
	defer resp.Body.Close()

	limited := io.LimitReader(resp.Body, maxBodyBytes)
	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(io.LimitReader(limited, 512))
		return fmt.Errorf("HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(body)))
	}
	if err := json.NewDecoder(limited).Decode(v); err != nil {
		return fmt.Errorf("decode: %w", err)
	}
	return nil
}

var (
	reSectionHeader = regexp.MustCompile(`^\.([A-Z0-9 /&(),:'-]+?)\.\.\.(.*)$`)
	reMultiSpace    = regexp.MustCompile(`[ \t]{2,}`)
)

// ParseAFD extracts structured sections from an NWS Area Forecast Discussion product text.
func ParseAFD(text, wfo, productID, issuingOffice string, issuedAt time.Time) *models.AFDReport {
	sections, forecaster := parseProductSections(text)
	rep := &models.AFDReport{
		ProductID:     productID,
		WFO:           wfo,
		IssuingOffice: issuingOffice,
		IssuedAt:      issuedAt,
		Forecaster:    forecaster,
		Sections:      sections,
		RawText:       text,
	}

	var shortParts []string
	for _, sec := range sections {
		upper := strings.ToUpper(sec.Name)
		switch {
		case strings.Contains(upper, "KEY MESSAGE"):
			rep.KeyMessages = appendParagraph(rep.KeyMessages, sec.Body)
		case strings.Contains(upper, "SYNOPSIS"):
			rep.Synopsis = appendParagraph(rep.Synopsis, sec.Body)
		case strings.Contains(upper, "NEAR TERM") || strings.Contains(upper, "SHORT TERM") || strings.Contains(upper, "UPDATE") || upper == "DISCUSSION":
			shortParts = append(shortParts, sec.Body)
		case strings.Contains(upper, "LONG TERM") || strings.Contains(upper, "EXTENDED"):
			rep.LongTerm = appendParagraph(rep.LongTerm, sec.Body)
		case strings.Contains(upper, "AVIATION"):
			rep.Aviation = appendParagraph(rep.Aviation, sec.Body)
		case strings.Contains(upper, "SPOTTER"):
			rep.Spotter = appendParagraph(rep.Spotter, sec.Body)
		}
	}
	rep.ShortTerm = strings.Join(shortParts, "\n\n")
	return rep
}

// ParseHWO extracts Day 1, Days 2-7, and Spotter sections from an NWS Hazardous Weather Outlook.
func ParseHWO(text, wfo, productID, issuingOffice string, issuedAt time.Time) *models.HWOReport {
	sections, _ := parseProductSections(text)
	rep := &models.HWOReport{
		ProductID:     productID,
		WFO:           wfo,
		IssuingOffice: issuingOffice,
		IssuedAt:      issuedAt,
		Sections:      sections,
		RawText:       text,
	}

	for _, sec := range sections {
		upper := strings.ToUpper(sec.Name)
		switch {
		case strings.Contains(upper, "DAY ONE") || strings.Contains(upper, "DAY 1"):
			rep.Day1 = appendParagraph(rep.Day1, sec.Body)
		case strings.Contains(upper, "DAYS TWO") || strings.Contains(upper, "DAYS 2"):
			rep.Days2To7 = appendParagraph(rep.Days2To7, sec.Body)
		case strings.Contains(upper, "SPOTTER"):
			rep.Spotter = appendParagraph(rep.Spotter, sec.Body)
		}
	}

	hasAnyDay := rep.Day1 != "" || rep.Days2To7 != ""
	day1Quiet := rep.Day1 == "" || strings.Contains(strings.ToLower(rep.Day1), "no hazardous weather is expected")
	days2Quiet := rep.Days2To7 == "" || strings.Contains(strings.ToLower(rep.Days2To7), "no hazardous weather is expected")
	rep.NoHazards = hasAnyDay && day1Quiet && days2Quiet

	return rep
}

func appendParagraph(existing, next string) string {
	if existing == "" {
		return next
	}
	if next == "" {
		return existing
	}
	return existing + "\n\n" + next
}

func parseProductSections(raw string) ([]models.BriefingSection, string) {
	normalized := strings.ReplaceAll(raw, "\r\n", "\n")
	lines := strings.Split(normalized, "\n")

	var sections []models.BriefingSection
	var currentName string
	var currentLines []string
	var forecaster string
	inTrailer := false

	flush := func() {
		if currentName == "" {
			return
		}
		body := reflowProse(currentLines)
		if body != "" {
			sections = append(sections, models.BriefingSection{
				Name: cleanSectionTitle(currentName),
				Body: body,
			})
		}
		currentName = ""
		currentLines = nil
	}

	for _, line := range lines {
		trimmed := strings.TrimSpace(line)
		if trimmed == "$$" {
			flush()
			inTrailer = true
			continue
		}
		if trimmed == "&&" {
			flush()
			continue
		}
		if inTrailer {
			if trimmed != "" && forecaster == "" && !strings.HasPrefix(trimmed, "For more") {
				forecaster = strings.Trim(trimmed, ". ")
			}
			continue
		}
		if m := reSectionHeader.FindStringSubmatch(trimmed); m != nil {
			flush()
			currentName = strings.TrimSpace(m[1])
			if rest := strings.TrimSpace(m[2]); rest != "" {
				currentLines = append(currentLines, rest)
			}
			continue
		}
		if currentName != "" {
			currentLines = append(currentLines, line)
		}
	}
	flush()
	return sections, forecaster
}

func cleanSectionTitle(raw string) string {
	s := strings.TrimSpace(raw)
	s = strings.TrimSuffix(s, "...")
	return s
}

func reflowProse(lines []string) string {
	var paragraphs []string
	var cur []string

	flushPara := func() {
		if len(cur) == 0 {
			return
		}
		joined := strings.Join(cur, " ")
		joined = reMultiSpace.ReplaceAllString(joined, " ")
		joined = strings.TrimSpace(joined)
		if joined != "" {
			paragraphs = append(paragraphs, joined)
		}
		cur = nil
	}

	for _, line := range lines {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" {
			flushPara()
			continue
		}
		if strings.HasPrefix(trimmed, "- ") || strings.HasPrefix(trimmed, "* ") || strings.HasPrefix(trimmed, "•") {
			flushPara()
			paragraphs = append(paragraphs, reMultiSpace.ReplaceAllString(trimmed, " "))
			continue
		}
		cur = append(cur, trimmed)
	}
	flushPara()
	return strings.Join(paragraphs, "\n\n")
}
