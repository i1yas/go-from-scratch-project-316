package engine

import (
	"net/http"
	"strings"
)

type documentType string

const (
	documentTypeHTML documentType = "html"
	documentTypeRSS  documentType = "rss"
	documentTypeXML  documentType = "xml"
)

var contentTypeToDocumentType = map[string]documentType{
	"text/html":           documentTypeHTML,
	"application/rss+xml": documentTypeRSS,
	"application/xml":     documentTypeXML,
	"text/atom+xml":       documentTypeRSS,
	"text/xml":            documentTypeXML,
}

func documentTypeFromContentType(contentType string) (documentType, bool) {
	if contentType == "" {
		return "", false
	}

	contentType = strings.ToLower(contentType)

	parts := strings.Split(contentType, ";")
	t := strings.TrimSpace(parts[0])

	docType, ok := contentTypeToDocumentType[t]
	if !ok {
		return "", false
	}

	return docType, true
}

func responseContainsDocument(resp *http.Response) bool {
	_, isDocument := documentTypeFromContentType(resp.Header.Get("Content-Type"))
	return isDocument
}
