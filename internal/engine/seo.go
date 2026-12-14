package engine

import (
	"strings"
	"unicode"

	"github.com/PuerkitoBio/goquery"
)

// PageSEO contains page's SEO report
type PageSEO struct {
	HasTitle       bool
	HasDescription bool
	HasH1          bool
	Title          string
	Description    string
}

func analyzeSEO(doc *goquery.Document, docType documentType) PageSEO {
	switch docType {
	case documentTypeHTML:
		return analyzeSEOFromHTML(doc)
	case documentTypeRSS, documentTypeXML:
		return analyzeSEOFromXML(doc)
	default:
		return PageSEO{}
	}
}

func analyzeSEOFromHTML(doc *goquery.Document) PageSEO {
	seo := PageSEO{}

	titleSel := doc.
		Find("html > head > title")

	seo.HasTitle = titleSel.Length() > 0

	seo.Title = trimSpaceSymbols(titleSel.First().Text())

	descSel := doc.
		Find(`html > head > meta[name="description" i]`)

	seo.HasDescription = descSel.Length() > 0

	desc, ok := descSel.
		Attr("content")
	if ok {
		seo.Description = trimSpaceSymbols(desc)
	}

	seo.HasH1 = doc.Find(`h1`).Length() > 0

	return seo
}

func analyzeSEOFromXML(doc *goquery.Document) PageSEO {
	seo := PageSEO{}

	titleSel := doc.Find("title")

	seo.HasTitle = titleSel.Length() > 0
	seo.Title = trimSpaceSymbols(titleSel.First().Text())

	return seo
}

func trimSpaceSymbols(content string) string {
	return strings.TrimFunc(content, func(r rune) bool {
		return unicode.IsSpace(r)
	})
}
