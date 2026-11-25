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

var ErrInvalidRootURL = errors.New("invalid root url")

// Engine is crawler engine
type Engine struct {
	rootURL         *url.URL
	userAgent       string
	delay           time.Duration
	depth           int
	pages           []pageResult
	lastRequestTime *time.Time
	concurrency     int

	reqstr *requester.Requester
	clock  func() time.Time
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

	client := opts.HTTPClient
	client.Timeout = opts.Timeout

	reqstr := requester.NewRequester(requester.Options{
		Retries: opts.Retries,
		Client:  client,
	})

	return &Engine{
		rootURL:     rootURL,
		userAgent:   opts.UserAgent,
		delay:       opts.Delay,
		depth:       opts.Depth,
		concurrency: opts.Concurrency,
		pages:       []pageResult{},
		reqstr:      reqstr,
		clock:       opts.Clock,
	}, nil
}

// Analyze crawls website
func (e *Engine) Analyze(ctx context.Context) (Report, error) {
	e.pages = e.analyzeLinks(ctx)

	report := e.generateReport()

	return report, nil
}

func (e *Engine) analyzeLinks(ctx context.Context) []pageResult {
	depth := 0
	links := []link{
		{
			url:   e.rootURL,
			typ:   htmlparser.LinkTypeAnchor,
			depth: 0,
		},
	}

	assets := map[string]*assetResult{}

	visited := map[string]bool{
		e.rootURL.String(): true,
	}

	var pages []pageResult

	for len(links) > 0 {
		if depth > e.depth {
			break
		}

		var next []link

		results, err := e.runPool(ctx, links)
		if err != nil {
			return pages
		}

		for _, r := range results {
			switch v := r.(type) {
			case *pageResult:
				if v.hasError() && v.depth > 0 {
					v.parent.brokenLinks[v.key()] = &BrokenLink{
						URL:        v.url,
						StatusCode: v.statusCode,
						Error:      v.err,
					}

					break
				}

				if e.isInternalURL(v.url) {
					pages = append(pages, *v)

					for _, l := range v.links {
						linkURL := l.url.String()

						cachedAsset, ok := assets[linkURL]
						if ok {
							v.assets[linkURL] = cachedAsset
							continue
						}

						if visited[linkURL] {
							continue
						}

						visited[linkURL] = true

						next = append(next, l)
					}
				}
			case *assetResult:
				assets[v.key()] = v
				v.parent.assets[v.key()] = v

			default:
				break
			}
		}

		links = next
		depth += 1
	}

	return pages
}

func (e *Engine) runPool(ctx context.Context, links []link) ([]result, error) {
	out := make(chan result, e.concurrency)

	var results []result

	for _, l := range links {
		go func() {
			r, err := e.analyzeLink(ctx, l)
			if err != nil {
				return
			}

			select {
			case out <- r:
				return
			case <-ctx.Done():
				return
			}
		}()
	}

	for range len(links) {
		select {
		case r, ok := <-out:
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

func (e *Engine) analyzeLink(ctx context.Context, l link) (result, error) {
	switch l.typ {
	case htmlparser.LinkTypeAnchor:
		return e.analyzePage(ctx, l)
	default:
		return e.analyzeAsset(ctx, l)
	}
}

func (e *Engine) analyzePage(ctx context.Context, l link) (result, error) {
	req, err := e.reqstr.PrepareRequest(ctx, "GET", "", l.url)
	if err != nil {
		return nil, err
	}

	resp, err := e.reqstr.Do(req)
	if errors.Is(err, context.Canceled) {
		return nil, err
	}

	p := &pageResult{
		url:          l.url,
		depth:        l.depth,
		discoveredAt: e.clock(),
		assets:       map[string]*assetResult{},
		brokenLinks:  map[string]*BrokenLink{},
		parent:       l.parent,
	}

	if err != nil {
		p.err = err
		p.status = "error"

		return p, nil
	}

	if resp.StatusCode >= 400 {
		p.status = statusText(resp.Status)
		p.statusCode = resp.StatusCode

		return p, nil
	}

	p.status = statusText(resp.Status)
	p.statusCode = resp.StatusCode

	// TODO: check if url is internal/external

	doc, err := goquery.NewDocumentFromReader(resp.Body)
	if err != nil {
		return nil, err
	}

	docType, isDocument := documentTypeFromContentType(resp.Header.Get("Content-Type"))

	if !isDocument {
		if p.depth == 0 {
			return p, nil
		}

		return &omitedResult{}, nil
	}

	p.seo = analyzeSEO(doc, docType)

	links := htmlparser.ExtractLinks(doc, p.url)

	p.links = make([]link, 0, len(links))

	for _, l := range links {
		if err := weburl.ValidateURL(l.URL); err != nil {
			continue
		}

		weburl.NormalizeURL(l.URL)

		p.links = append(p.links, link{
			url:    l.URL,
			typ:    l.Type,
			depth:  p.depth + 1,
			parent: p,
		})
	}

	return p, nil
}

func (e *Engine) analyzeAsset(ctx context.Context, l link) (*assetResult, error) {
	asset := &assetResult{
		url:    l.url,
		typ:    linkTypeToAssetType(l.typ),
		parent: l.parent,
	}

	req, err := e.reqstr.PrepareRequest(ctx, "GET", "", l.url)
	if err != nil {
		return nil, err
	}

	resp, err := e.reqstr.Do(req)
	if err != nil {
		asset.err = err
		return asset, nil
	}

	if resp.StatusCode >= 400 {
		asset.statusCode = resp.StatusCode
		return asset, nil
	}

	sizeBytes, err := responseBodySize(resp)
	if err != nil {
		return nil, err
	}

	asset.statusCode = resp.StatusCode
	asset.sizeBytes = sizeBytes

	return asset, nil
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

func (e *Engine) isInternalURL(u *url.URL) bool {
	return e.rootURL.Host == u.Host
}
