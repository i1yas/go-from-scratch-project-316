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

var ErrInvalidRootURL = errors.New("invalid root url")

// Engine is crawler engine
type Engine struct {
	rootURL     *url.URL
	depth       int
	pages       []pageResult
	concurrency int

	reqstr *requester.Requester
	clock  func() time.Time

	assets               map[string]*assetResult
	brokenLinks          map[string]*BrokenLink
	assetToParentsMapper map[string][]*pageResult
	pageToParentsMapper  map[string][]*pageResult
	visitedLinks         map[string]bool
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
		Retries:   opts.Retries,
		Delay:     opts.Delay,
		UserAgent: opts.UserAgent,
		Timeout:   opts.Timeout,
		Client:    opts.HTTPClient,
		Clock:     opts.Clock,
	})

	return &Engine{
		rootURL:     rootURL,
		depth:       opts.Depth,
		concurrency: opts.Concurrency,
		pages:       []pageResult{},
		reqstr:      reqstr,
		clock:       opts.Clock,

		assets:               map[string]*assetResult{},
		brokenLinks:          map[string]*BrokenLink{},
		assetToParentsMapper: map[string][]*pageResult{},
		pageToParentsMapper:  map[string][]*pageResult{},
		visitedLinks:         map[string]bool{},
	}, nil
}

// Analyze crawls website
func (e *Engine) Analyze(ctx context.Context) (Report, error) {
	err := e.analyzeLinks(ctx)
	if err != nil && !errors.Is(err, context.Canceled) {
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
		results, err := e.processLinksBatch(ctx, links)
		if err != nil && !errors.Is(err, context.Canceled) {
			return err
		}

		links = e.processResults(results)
	}

	e.attachAssetsToPages()
	e.attachBrokenLinksToPages()

	return ctx.Err()
}

func (e *Engine) processLinksBatch(ctx context.Context, links []link) ([]result, error) {
	jobs := make(chan link, len(links))
	resultsCh := make(chan result, e.concurrency)

	var results []result

	for range e.concurrency {
		go e.worker(ctx, workerParams{
			jobs:    jobs,
			results: resultsCh,
		})
	}

	for _, l := range links {
		jobs <- l
	}

	close(jobs)

	for range len(links) {
		select {
		case r, ok := <-resultsCh:
			if !ok {
				return results, ctx.Err()
			}

			results = append(results, r)
		case <-ctx.Done():
			return results, ctx.Err()
		}
	}

	return results, nil
}

func (e *Engine) processResults(results []result) []link {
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
					Error:      v.err,
				}
			}
		default:
			break
		}
	}

	return nextLinks
}

func (e *Engine) processPageResult(page *pageResult) []link {
	var nextLinks []link

	e.visitedLinks[page.key()] = true

	if page.hasError() && page.depth > 0 {
		bl := &BrokenLink{
			URL:        page.url,
			StatusCode: page.statusCode,
			Error:      page.err,
		}
		e.brokenLinks[page.key()] = bl

		return nil
	}

	if e.isInternalURL(page.url) {
		e.pages = append(e.pages, *page)

		for _, l := range page.links {
			linkURL := l.url.String()

			switch l.typ {
			case assetLink:
				e.assetToParentsMapper[linkURL] = append(e.assetToParentsMapper[linkURL], page)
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
	for assetURL, pagesWithAsset := range e.assetToParentsMapper {
		asset, ok := e.assets[assetURL]
		if !ok {
			continue
		}

		for _, p := range pagesWithAsset {
			p.assets[assetURL] = asset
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

	for assetURL, pagesWithAsset := range e.assetToParentsMapper {
		bl, isBroken := e.brokenLinks[assetURL]
		if !isBroken {
			continue
		}

		for _, p := range pagesWithAsset {
			p.brokenLinks[assetURL] = bl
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

		select {
		case l, ok := <-jobs:
			if !ok {
				return
			}

			linkToAnalyze = l
		case <-ctx.Done():
			return
		}

		r, err := e.analyzeLink(ctx, linkToAnalyze)
		if err != nil {
			continue
		}

		select {
		case results <- r:
			continue
		case <-ctx.Done():
			return
		}
	}
}

func (e *Engine) analyzeLink(ctx context.Context, l link) (result, error) {
	switch l.typ {
	case pageLink:
		return e.analyzePage(ctx, l)
	case assetLink:
		return e.analyzeAsset(ctx, l)
	default:
		return nil, errors.New("unsupported link type")
	}
}

func (e *Engine) analyzePage(ctx context.Context, l link) (result, error) {
	p := &pageResult{
		url:          l.url,
		depth:        l.depth,
		discoveredAt: e.clock(),
		assets:       map[string]*assetResult{},
		brokenLinks:  map[string]*BrokenLink{},
		parent:       l.parent,
	}

	if p.depth != 0 {
		ok, checkResult, err := e.checkPage(ctx, p, l)
		if ok {
			return checkResult, err
		}

		defer closeBody(p.checkResp)
	}

	resp, reqErr := e.loadURL(ctx, l.url, p.checkResp)
	if errors.Is(reqErr, context.Canceled) {
		return nil, reqErr
	}

	defer closeBody(resp)

	if e.analyzePageRedirect(p, resp) {
		return p, nil
	}

	if e.analyzePageError(p, resp, reqErr) {
		return p, nil
	}

	p.status = statusText(resp.Status)
	p.statusCode = resp.StatusCode

	return e.analyzePageContent(p, resp)
}

func (e *Engine) checkPage(ctx context.Context, p *pageResult, l link) (bool, result, error) {
	resp, reqErr := e.checkURL(ctx, l.url)
	p.checkResp = resp

	if errors.Is(reqErr, context.Canceled) {
		return true, nil, reqErr
	}

	if e.analyzePageRedirect(p, resp) {
		return true, p, nil
	}

	if e.analyzePageError(p, resp, reqErr) {
		return true, p, nil
	}

	if !responseContainsDocument(resp) || e.isExternalURL(p.url) {
		return true, &omitedResult{}, nil
	}

	return false, nil, nil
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

func (e *Engine) analyzePageContent(page *pageResult, resp *http.Response) (result, error) {
	docType, isDocument := documentTypeFromContentType(resp.Header.Get("Content-Type"))

	if !isDocument {
		if page.depth == 0 {
			return page, nil
		}

		return &omitedResult{}, nil
	}

	doc, err := goquery.NewDocumentFromReader(resp.Body)
	if err != nil && e.analyzePageError(page, nil, err) {
		return page, nil
	}

	page.seo = analyzeSEO(doc, docType)

	if page.depth == e.depth {
		return page, nil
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

	return page, nil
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

func (e *Engine) analyzeAsset(ctx context.Context, l link) (result, error) {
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
	if errors.Is(reqErr, context.Canceled) {
		return nil, reqErr
	}

	if e.analyzeAssetError(asset, resp, reqErr) {
		return asset, nil
	}

	sizeBytes, err := responseBodySize(resp)
	if err != nil {
		asset.err = err
		return asset, nil
	}

	if sizeBytes > 0 {
		asset.statusCode = resp.StatusCode
		asset.sizeBytes = sizeBytes

		return asset, nil
	}

	resp, reqErr = e.loadURL(ctx, l.url, resp)
	if errors.Is(reqErr, context.Canceled) {
		return nil, reqErr
	}

	if e.analyzeAssetError(asset, resp, reqErr) {
		return asset, nil
	}

	sizeBytes, err = responseBodySize(resp)
	if err != nil {
		asset.err = err
		return asset, nil
	}

	asset.statusCode = resp.StatusCode
	asset.sizeBytes = sizeBytes

	return asset, nil
}

func (e *Engine) analyzeAssetError(asset *assetResult, resp *http.Response, reqErr error) bool {
	if reqErr != nil {
		asset.err = reqErr
		return true
	}

	if resp.StatusCode >= 400 {
		asset.statusCode = resp.StatusCode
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
				Error:      asset.err,
			}
		}

		pages = append(pages, PageReport{
			URL:          page.url,
			Depth:        page.depth,
			HTTPStatus:   page.statusCode,
			Status:       page.status,
			Error:        page.err,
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
	req, err := e.reqstr.PrepareRequest(ctx, "HEAD", "GET", u)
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

	req, err := e.reqstr.PrepareRequest(ctx, "GET", "", u)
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
	return e.rootURL.Host == u.Host
}

func (e *Engine) isExternalURL(u *url.URL) bool {
	return !e.isInternalURL(u)
}
