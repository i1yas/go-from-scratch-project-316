package engine

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"time"

	"github.com/PuerkitoBio/goquery"

	"code/internal/engine/requester"
	"code/internal/htmlparser"
	"code/internal/weburl"
)

var (
	ErrInvalidRootURL  = errors.New("invalid root url")
	ErrUnexpectedError = errors.New("unexpected error")
)

// Engine is crawler engine
type Engine struct {
	rootURL         *url.URL
	originalRootURL *url.URL
	depth           int
	pages           []pageResult
	concurrency     int

	reqstr *requester.Requester
	clock  func() time.Time

	assets              map[string]*assetResult
	brokenLinks         map[string]*BrokenLink
	assetToLinksMapper  map[string][]link
	pageToParentsMapper map[string][]*pageResult

	visitedPages  map[string]bool
	visitedAssets map[string]bool
}

// New constructs new crawler engine
func New(opts Options) (*Engine, error) {
	if opts.Concurrency == 0 {
		opts.Concurrency = 1
	}

	if opts.Clock == nil {
		opts.Clock = time.Now
	}

	if err := validateOptions(opts); err != nil {
		return nil, err
	}

	rootURL, originalRootURL, err := parseRootURL(opts.URL)
	if err != nil {
		return nil, fmt.Errorf("%w '%s': %w", ErrInvalidRootURL, opts.URL, err)
	}

	reqstr := requester.NewRequester(requester.Options{
		Retries:     opts.Retries,
		Delay:       opts.Delay,
		BackoffBase: opts.BackoffBase,
		UserAgent:   opts.UserAgent,
		Timeout:     opts.Timeout,
		Client:      opts.HTTPClient,
		Clock:       opts.Clock,
	})

	return &Engine{
		rootURL:         rootURL,
		originalRootURL: originalRootURL,
		depth:           opts.Depth,
		concurrency:     opts.Concurrency,
		pages:           []pageResult{},
		reqstr:          reqstr,
		clock:           opts.Clock,

		assets:              map[string]*assetResult{},
		brokenLinks:         map[string]*BrokenLink{},
		assetToLinksMapper:  map[string][]link{},
		pageToParentsMapper: map[string][]*pageResult{},
		visitedPages:        map[string]bool{},
		visitedAssets:       map[string]bool{},
	}, nil
}

func parseRootURL(rawURL string) (*url.URL, *url.URL, error) {
	originalRootURL, err := url.Parse(rawURL)
	if err != nil {
		return nil, nil, err
	}

	rootURL, err := weburl.FromURL(originalRootURL)
	if err != nil {
		return nil, nil, err
	}

	return rootURL, originalRootURL, nil
}

// Analyze crawls website
func (e *Engine) Analyze(ctx context.Context) (Report, error) {
	err := e.analyzeLinks(ctx)
	if err != nil && !isContextError(err) {
		return Report{}, err
	}

	report := e.generateReport()

	return report, err
}

func (e *Engine) analyzeLinks(ctx context.Context) error {
	links := []link{
		{
			url:         e.rootURL,
			originalURL: e.originalRootURL,
			typ:         pageLink,
			depth:       0,
		},
	}

	e.visitedPages[e.rootURL.String()] = true

	for len(links) > 0 {
		results := e.processLinksBatch(ctx, links)

		newLinks, err := e.processResults(results)
		if err != nil {
			return err
		}

		links = newLinks
	}

	e.attachAssetsToPages()
	e.attachBrokenLinksToPages()

	return ctx.Err()
}

func (e *Engine) processLinksBatch(ctx context.Context, links []link) []result {
	jobs := make(chan link, len(links))
	resultsCh := make(chan result, e.concurrency)

	var results []result

	workers := min(e.concurrency, len(links))

	for range workers {
		go e.worker(ctx, workerParams{
			jobs:    jobs,
			results: resultsCh,
		})
	}

	jobsCount := 0

	for _, ln := range links {
		if ctx.Err() != nil {
			break
		}

		jobs <- ln

		jobsCount++
	}

	close(jobs)

	for range jobsCount {
		r, ok := <-resultsCh
		if !ok {
			return results
		}

		results = append(results, r)
	}

	return results
}

func (e *Engine) processResults(results []result) ([]link, error) {
	var nextLinks []link

	for _, r := range results {
		switch v := r.(type) {
		case *pageResult:
			nextLinks = append(nextLinks, e.processPageResult(v)...)
		case *assetResult:
			e.assets[v.key()] = v
			e.visitedAssets[v.key()] = true

			if v.err != nil || v.statusCode >= 400 {
				e.brokenLinks[v.key()] = &BrokenLink{
					URL:        v.url,
					StatusCode: v.statusCode,
					Error:      v.errorMessage(),
				}
			}
		case *unexpectedErrorResult:
			return nil, fmt.Errorf("%w: %w", ErrUnexpectedError, v.err)
		}
	}

	return nextLinks, nil
}

func (e *Engine) processPageResult(page *pageResult) []link {
	e.visitedPages[page.key()] = true

	if page.hasError() && page.depth > 0 {
		e.brokenLinks[page.key()] = &BrokenLink{
			URL:        page.url,
			StatusCode: page.statusCode,
			Error:      page.errorMessage(),
		}

		return nil
	}

	if e.isExternalURL(page.url) {
		return nil
	}

	var nextLinks []link

	e.pages = append(e.pages, *page)

	for _, ln := range page.links {
		linkURL := ln.url.String()

		switch ln.typ {
		case assetLink:
			e.assetToLinksMapper[linkURL] = append(e.assetToLinksMapper[linkURL], ln)

			if e.visitedAssets[linkURL] {
				continue
			}

			e.visitedAssets[linkURL] = true
		case pageLink:
			e.pageToParentsMapper[linkURL] = append(e.pageToParentsMapper[linkURL], page)

			if e.visitedPages[linkURL] {
				continue
			}

			e.visitedPages[linkURL] = true
		}

		nextLinks = append(nextLinks, ln)
	}

	return nextLinks
}

func (e *Engine) attachAssetsToPages() {
	for assetURL, linksWithAsset := range e.assetToLinksMapper {
		cachedAsset, ok := e.assets[assetURL]
		if !ok {
			continue
		}

		for _, assetLink := range linksWithAsset {
			if assetLink.parent == nil {
				continue
			}

			asset := *cachedAsset
			asset.typ = assetTypeFromLink(assetLink)
			assetLink.parent.assets[assetURL] = &asset
		}
	}
}

func (e *Engine) attachBrokenLinksToPages() {
	for childPageURL, parentPages := range e.pageToParentsMapper {
		bl, isBroken := e.brokenLinks[childPageURL]
		if !isBroken {
			continue
		}

		for _, parentPage := range parentPages {
			parentPage.brokenLinks[childPageURL] = bl
		}
	}

	for assetURL, linksWithAsset := range e.assetToLinksMapper {
		bl, isBroken := e.brokenLinks[assetURL]
		if !isBroken {
			continue
		}

		for _, assetLink := range linksWithAsset {
			if assetLink.parent == nil {
				continue
			}

			assetLink.parent.brokenLinks[assetURL] = bl
		}
	}
}

type workerParams struct {
	jobs    <-chan link
	results chan<- result
}

func (e *Engine) worker(ctx context.Context, params workerParams) {
	jobs := params.jobs
	results := params.results

	for {
		var linkToAnalyze link

		linkToAnalyze, ok := <-jobs
		if !ok {
			return
		}

		r := e.analyzeLink(ctx, linkToAnalyze)

		results <- r
	}
}

func (e *Engine) analyzeLink(ctx context.Context, ln link) result {
	switch ln.typ {
	case pageLink:
		if e.isExternalURL(ln.url) {
			return e.checkPage(ctx, ln)
		}

		return e.analyzePage(ctx, ln, nil)
	case assetLink:
		return e.analyzeAsset(ctx, ln)
	default:
		return &unexpectedErrorResult{
			err: fmt.Errorf("unsupported link type '%s'", ln.typ),
		}
	}
}

func (e *Engine) analyzePage(ctx context.Context, ln link, lastResult *requester.Result) result {
	page := &pageResult{
		url:          ln.url,
		depth:        ln.depth,
		discoveredAt: e.clock(),
		assets:       map[string]*assetResult{},
		brokenLinks:  map[string]*BrokenLink{},
		parent:       ln.parent,
	}

	loadResult, err := e.loadURL(ctx, ln.originalURL, lastResult)
	if err != nil {
		return &unexpectedErrorResult{err: err}
	}

	defer loadResult.CleanupIgnoreError()

	if e.analyzePageError(page, loadResult) {
		return page
	}

	loadResp := loadResult.Response

	page.status = statusText(loadResp.Status)
	page.statusCode = loadResp.StatusCode

	return e.analyzePageContent(ctx, ln, page, loadResult)
}

func (e *Engine) checkPage(ctx context.Context, ln link) result {
	page := &pageResult{
		url:          ln.url,
		depth:        ln.depth,
		discoveredAt: e.clock(),
		parent:       ln.parent,
	}

	checkResult, err := e.checkURL(ctx, ln.originalURL, nil)
	if err != nil {
		return &unexpectedErrorResult{err: err}
	}

	defer checkResult.CleanupIgnoreError()

	if e.analyzePageError(page, checkResult) {
		return page
	}

	return &omittedResult{}
}

func (e *Engine) analyzePageContent(
	ctx context.Context,
	ln link,
	page *pageResult,
	reqResult requester.Result,
) result {
	resp := reqResult.Response

	finalURL := reqResult.Response.Request.URL
	if e.isExternalURL(finalURL) {
		return page
	}

	docType, isDocument := documentTypeFromContentType(resp.Header.Get("Content-Type"))

	if !isDocument {
		if page.depth == 0 {
			return page
		}

		return &omittedResult{}
	}

	doc, err := goquery.NewDocumentFromReader(resp.Body)
	if err != nil {
		if e.reqstr.RetriesLeft(reqResult) > 0 {
			return e.analyzePage(ctx, ln, &reqResult)
		}

		if e.analyzePageError(page, requester.Result{Err: err}) {
			return page
		}
	}

	page.seo = analyzeSEO(doc, docType)

	if page.depth == e.depth {
		return page
	}

	links := htmlparser.ExtractLinks(doc, finalURL)

	page.links = make([]link, 0, len(links))

	for _, docLink := range links {
		docURL, err := weburl.FromURL(docLink.URL)
		if err != nil {
			continue
		}

		page.links = append(page.links, link{
			url:         docURL,
			originalURL: docLink.URL,
			typ:         linkSourceToLinkType(docLink.Source),
			source:      &docLink.Source,
			depth:       page.depth + 1,
			parent:      page,
		})
	}

	return page
}

func (e *Engine) analyzePageError(page *pageResult, reqResult requester.Result) bool {
	if reqResult.Err != nil {
		page.err = reqResult.Err
		page.status = "error"
		page.statusCode = 0

		return true
	}

	resp := reqResult.Response

	if resp.StatusCode >= 400 {
		page.err = nil
		page.status = statusText(resp.Status)
		page.statusCode = resp.StatusCode

		return true
	}

	return false
}

func (e *Engine) analyzeAsset(ctx context.Context, ln link) result {
	checkResult, done := e.analyzeAssetSize(ctx, ln, e.checkURL, nil)
	if done {
		return checkResult
	}

	loadResult, _ := e.analyzeAssetSize(ctx, ln, e.loadURL, nil)

	return loadResult
}

func (e *Engine) analyzeAssetSize(
	ctx context.Context,
	ln link,
	fetch func(context.Context, *url.URL, *requester.Result) (requester.Result, error),
	lastReqResult *requester.Result,
) (result, bool) {
	asset := &assetResult{
		url:    ln.url,
		typ:    assetTypeFromLink(ln),
		parent: ln.parent,
	}

	reqResult, err := fetch(ctx, ln.originalURL, lastReqResult)
	if err != nil {
		return &unexpectedErrorResult{err: err}, true
	}

	defer reqResult.CleanupIgnoreError()

	if e.analyzeAssetError(asset, reqResult) {
		return asset, true
	}

	sizeBytes, err := responseBodySize(reqResult.Response)
	if err != nil {
		if e.reqstr.RetriesLeft(reqResult) > 0 {
			reqResult.CleanupIgnoreError()

			return e.analyzeAssetSize(ctx, ln, e.loadURL, &reqResult)
		}

		asset.err = err

		return asset, true
	}

	asset.statusCode = reqResult.Response.StatusCode
	asset.sizeBytes = sizeBytes

	return asset, sizeBytes > 0
}

func (e *Engine) analyzeAssetError(asset *assetResult, reqResult requester.Result) bool {
	if reqResult.Err != nil {
		asset.err = reqResult.Err
		return true
	}

	resp := reqResult.Response

	if resp.StatusCode >= 400 {
		asset.statusCode = resp.StatusCode
		asset.status = statusText(resp.Status)

		return true
	}

	return false
}

func (e *Engine) generateReport() Report {
	pages := make([]PageReport, 0)

	for _, page := range e.pages {
		assets := make(map[string]*Asset, len(page.assets))

		for key, asset := range page.assets {
			assets[key] = &Asset{
				URL:        asset.url,
				Type:       asset.typ,
				StatusCode: asset.statusCode,
				SizeBytes:  asset.sizeBytes,
				Error:      asset.errorMessage(),
			}
		}

		pages = append(pages, PageReport{
			URL:          page.url,
			Depth:        page.depth,
			HTTPStatus:   page.statusCode,
			Status:       page.status,
			Error:        errorMessage(page.err),
			SEO:          page.seo,
			Assets:       assets,
			BrokenLinks:  page.brokenLinks,
			DiscoveredAt: page.discoveredAt,
		})
	}

	return Report{
		RootURL:     e.rootURL,
		Depth:       e.depth,
		GeneratedAt: e.clock(),
		Pages:       pages,
	}
}

func (e *Engine) checkURL(ctx context.Context, u *url.URL, lastResult *requester.Result) (requester.Result, error) {
	req, err := e.reqstr.PrepareRequest("HEAD", "GET", u)
	if err != nil {
		return requester.Result{}, err
	}

	return e.reqstr.Do(ctx, req, lastResult), nil
}

func (e *Engine) loadURL(ctx context.Context, u *url.URL, lastResult *requester.Result) (requester.Result, error) {
	req, err := e.reqstr.PrepareRequest("GET", "", u)
	if err != nil {
		return requester.Result{}, err
	}

	return e.reqstr.Do(ctx, req, lastResult), nil
}

func (e *Engine) isInternalURL(u *url.URL) bool {
	if e.rootURL.Scheme != u.Scheme {
		return false
	}

	if e.rootURL.Host == u.Host {
		return true
	}

	return e.rootURL.Hostname() == u.Hostname() &&
		weburl.PortOrFallback(e.rootURL) == weburl.PortOrFallback(u)
}

func (e *Engine) isExternalURL(u *url.URL) bool {
	return !e.isInternalURL(u)
}

func isContextError(err error) bool {
	return errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded)
}

func errorMessage(err error) string {
	if err != nil {
		return err.Error()
	}

	return ""
}
