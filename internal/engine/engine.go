package engine

import (
	"context"
	"errors"
	"fmt"
	"net/http"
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
	rootURL     *url.URL
	depth       int
	pages       []pageResult
	concurrency int

	reqstr *requester.Requester
	clock  func() time.Time

	assets              map[string]*assetResult
	brokenLinks         map[string]*BrokenLink
	assetToLinksMapper  map[string][]link
	pageToParentsMapper map[string][]*pageResult
	visitedLinks        map[string]bool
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

	rootURL, err := weburl.Parse(opts.URL)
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
		rootURL:     rootURL,
		depth:       opts.Depth,
		concurrency: opts.Concurrency,
		pages:       []pageResult{},
		reqstr:      reqstr,
		clock:       opts.Clock,

		assets:              map[string]*assetResult{},
		brokenLinks:         map[string]*BrokenLink{},
		assetToLinksMapper:  map[string][]link{},
		pageToParentsMapper: map[string][]*pageResult{},
		visitedLinks:        map[string]bool{},
	}, nil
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
			url:   e.rootURL,
			typ:   pageLink,
			depth: 0,
		},
	}

	e.visitedLinks[e.rootURL.String()] = true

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

	for _, l := range links {
		if ctx.Err() != nil {
			break
		}

		jobs <- l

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
			e.visitedLinks[v.key()] = true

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
	var nextLinks []link

	e.visitedLinks[page.key()] = true

	if page.hasError() && page.depth > 0 {
		e.brokenLinks[page.key()] = &BrokenLink{
			URL:        page.url,
			StatusCode: page.statusCode,
			Error:      page.errorMessage(),
		}

		return nil
	}

	if e.isInternalURL(page.url) {
		e.pages = append(e.pages, *page)

		for _, l := range page.links {
			linkURL := l.url.String()

			switch l.typ {
			case assetLink:
				e.assetToLinksMapper[linkURL] = append(e.assetToLinksMapper[linkURL], l)
			case pageLink:
				e.pageToParentsMapper[linkURL] = append(e.pageToParentsMapper[linkURL], page)
			}

			if e.visitedLinks[linkURL] {
				continue
			}

			e.visitedLinks[linkURL] = true

			nextLinks = append(nextLinks, l)
		}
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

func (e *Engine) analyzeLink(ctx context.Context, l link) result {
	switch l.typ {
	case pageLink:
		return e.analyzePage(ctx, l)
	case assetLink:
		return e.analyzeAsset(ctx, l)
	default:
		return &unexpectedErrorResult{
			err: fmt.Errorf("unsupported link type '%s'", l.typ),
		}
	}
}

func (e *Engine) analyzePage(ctx context.Context, l link) result {
	p := &pageResult{
		url:          l.url,
		depth:        l.depth,
		discoveredAt: e.clock(),
		assets:       map[string]*assetResult{},
		brokenLinks:  map[string]*BrokenLink{},
		parent:       l.parent,
	}

	if p.depth != 0 {
		ok, checkResult := e.checkPage(ctx, p, l)
		if ok {
			return checkResult
		}

		defer closeBody(p.checkResp)
	}

	resp, reqErr := e.loadURL(ctx, l.url, p.checkResp)

	defer closeBody(resp)

	if e.analyzePageRedirect(p, resp) {
		return p
	}

	if e.analyzePageError(p, resp, reqErr) {
		return p
	}

	p.status = statusText(resp.Status)
	p.statusCode = resp.StatusCode

	return e.analyzePageContent(p, resp)
}

func (e *Engine) checkPage(ctx context.Context, p *pageResult, l link) (bool, result) {
	resp, reqErr := e.checkURL(ctx, l.url)
	p.checkResp = resp

	if e.analyzePageRedirect(p, resp) {
		return true, p
	}

	if e.analyzePageError(p, resp, reqErr) {
		return true, p
	}

	if !responseContainsDocument(resp) || e.isExternalURL(p.url) {
		return true, &omittedResult{}
	}

	return false, nil
}

func (e *Engine) analyzePageRedirect(page *pageResult, resp *http.Response) bool {
	rdResp := e.externalRedirect(resp)
	if rdResp != nil {
		page.status = statusText(rdResp.Status)
		page.statusCode = rdResp.StatusCode

		return true
	}

	return false
}

func (e *Engine) analyzePageContent(page *pageResult, resp *http.Response) result {
	docType, isDocument := documentTypeFromContentType(resp.Header.Get("Content-Type"))

	if !isDocument {
		if page.depth == 0 {
			return page
		}

		return &omittedResult{}
	}

	doc, err := goquery.NewDocumentFromReader(resp.Body)
	if err != nil && e.analyzePageError(page, nil, err) {
		return page
	}

	page.seo = analyzeSEO(doc, docType)

	if page.depth == e.depth {
		return page
	}

	links := htmlparser.ExtractLinks(doc, page.url)

	page.links = make([]link, 0, len(links))

	for _, docLink := range links {
		docURL, err := weburl.FromURL(docLink.URL)
		if err != nil {
			continue
		}

		page.links = append(page.links, link{
			url:    docURL,
			typ:    linkSourceToLinkType(docLink.Source),
			source: &docLink.Source,
			depth:  page.depth + 1,
			parent: page,
		})
	}

	return page
}

func (e *Engine) analyzePageError(page *pageResult, resp *http.Response, reqErr error) bool {
	if reqErr != nil {
		page.err = reqErr
		page.status = "error"
		page.statusCode = 0

		return true
	}

	if resp.StatusCode >= 400 {
		page.err = nil
		page.status = statusText(resp.Status)
		page.statusCode = resp.StatusCode

		return true
	}

	return false
}

func (e *Engine) analyzeAsset(ctx context.Context, l link) result {
	asset := &assetResult{
		url:    l.url,
		typ:    assetTypeFromLink(l),
		parent: l.parent,
	}

	var (
		resp   *http.Response
		reqErr error
	)

	defer func() {
		if resp != nil {
			resp.Body.Close() // nolint:errcheck
		}
	}()

	resp, reqErr = e.checkURL(ctx, l.url)

	if e.analyzeAssetError(asset, resp, reqErr) {
		return asset
	}

	sizeBytes, err := responseBodySize(resp)
	if err != nil {
		asset.err = err
		return asset
	}

	if sizeBytes > 0 {
		asset.statusCode = resp.StatusCode
		asset.sizeBytes = sizeBytes

		return asset
	}

	resp, reqErr = e.loadURL(ctx, l.url, resp)

	if e.analyzeAssetError(asset, resp, reqErr) {
		return asset
	}

	sizeBytes, err = responseBodySize(resp)
	if err != nil {
		asset.err = err
		return asset
	}

	asset.statusCode = resp.StatusCode
	asset.sizeBytes = sizeBytes

	return asset
}

func (e *Engine) analyzeAssetError(asset *assetResult, resp *http.Response, reqErr error) bool {
	if reqErr != nil {
		asset.err = reqErr
		return true
	}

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

func (e *Engine) checkURL(ctx context.Context, u *url.URL) (*http.Response, error) {
	req, err := e.reqstr.PrepareRequest("HEAD", "GET", u)
	if err != nil {
		return nil, err
	}

	return e.reqstr.Do(ctx, req)
}

func (e *Engine) loadURL(ctx context.Context, u *url.URL, checkResp *http.Response) (*http.Response, error) {
	shouldReuseCheckResp := checkResp != nil && checkResp.Request != nil && checkResp.Request.Method == "GET"

	if shouldReuseCheckResp {
		return checkResp, nil
	}

	req, err := e.reqstr.PrepareRequest("GET", "", u)
	if err != nil {
		return nil, err
	}

	return e.reqstr.Do(ctx, req)
}

func (e *Engine) externalRedirect(resp *http.Response) *http.Response {
	rdResp := lastRedirect(resp)

	if rdResp != nil {
		rdLocation, err := rdResp.Location()

		if err == nil && e.isExternalURL(rdLocation) {
			return rdResp
		}
	}

	return nil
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
