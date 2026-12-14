package engine

import (
	"strings"
	"testing"

	"github.com/PuerkitoBio/goquery"
	"github.com/stretchr/testify/require"
)

func TestAnalyzeSEO(t *testing.T) {
	cases := []struct {
		name    string
		input   string
		docType documentType
		want    PageSEO
	}{
		{
			name:    "html page follows all recommendations",
			docType: documentTypeHTML,
			input: `
			<html>
			<head>
				<title>Title</title>
				<meta name="description" content="Description">
			</head>
			<body>
				<h1>H1 Title<h1>
			</body>
			</html>
			`,
			want: PageSEO{
				HasTitle:       true,
				HasDescription: true,
				HasH1:          true,
				Title:          "Title",
				Description:    "Description",
			},
		},
		{
			name:    "html page has seo tags with extra spaces",
			docType: documentTypeHTML,
			input: `
			<html>
			<head>
				<title>  Title    </title>
				<meta name="description" content="  Description ">
			</head>
			<body>
				<h1>H1 Title<h1>
			</body>
			</html>
			`,
			want: PageSEO{
				HasTitle:       true,
				HasDescription: true,
				HasH1:          true,
				Title:          "Title",
				Description:    "Description",
			},
		},
		{
			name:    "html page has multiple titles",
			docType: documentTypeHTML,
			input: `
			<html>
			<head>
				<title>Title 1</title>
				<title>Title 2</title>
			</head>
			</html>
			`,
			want: PageSEO{
				HasTitle:       true,
				HasDescription: false,
				HasH1:          false,
				Title:          "Title 1",
				Description:    "",
			},
		},
		{
			name:    "html page has multiple descriptions",
			docType: documentTypeHTML,
			input: `
			<html>
			<head>
				<meta name="description" content="Description 1">
				<meta name="description" content="Description 2">
			</head>
			</html>
			`,
			want: PageSEO{
				HasTitle:       false,
				HasDescription: true,
				HasH1:          false,
				Title:          "",
				Description:    "Description 1",
			},
		},
		{
			name:    "html page has description with uppercase name attr",
			docType: documentTypeHTML,
			input: `
			<html>
			<head>
				<meta name="DESCRIPTION" content="My name attr in uppercase">
			</head>
			</html>
			`,
			want: PageSEO{
				HasTitle:       false,
				HasDescription: true,
				HasH1:          false,
				Title:          "",
				Description:    "My name attr in uppercase",
			},
		},
		{
			name:    "html page has empty title",
			docType: documentTypeHTML,
			input: `
			<html>
			<head>
				<title></title>
			</head>
			</html>
			`,
			want: PageSEO{
				HasTitle:       true,
				HasDescription: false,
				HasH1:          false,
				Title:          "",
				Description:    "",
			},
		},
		{
			name:    "html page has empty meta description",
			docType: documentTypeHTML,
			input: `
			<html>
			<head>
				<meta name="description" content="">
			</head>
			</html>
			`,
			want: PageSEO{
				HasTitle:       false,
				HasDescription: true,
				HasH1:          false,
				Title:          "",
				Description:    "",
			},
		},
		{
			name:    "html page has empty h1",
			docType: documentTypeHTML,
			input: `
			<html>
			<body>
				<h1></h1>
			</body>
			</html>
			`,
			want: PageSEO{
				HasTitle:       false,
				HasDescription: false,
				HasH1:          true,
				Title:          "",
				Description:    "",
			},
		},
		{
			name:    "html page missing all seo tags",
			docType: documentTypeHTML,
			input: `
			<html>
				<head></head>
				<body></body>
			</html>
			`,
			want: PageSEO{
				HasTitle:       false,
				HasDescription: false,
				HasH1:          false,
				Title:          "",
				Description:    "",
			},
		},
		{
			name:    "rss feed has title",
			docType: documentTypeRSS,
			input: `
			<?xml version="1.0" encoding="utf-8"?>
			<rss version="2.0">
				<channel>
					<title>RSS-feed</title>
					<item>
						<title>Some post</title>
						<guid isPermaLink="false">1</guid>
						<link>link</link>
						<description>
						some description
						</description>
					</item>
				</channel>
			</rss>
			`,
			want: PageSEO{
				HasTitle:       true,
				HasDescription: false,
				HasH1:          false,
				Title:          "RSS-feed",
				Description:    "",
			},
		},
		{
			name:    "rss feed has empty title",
			docType: documentTypeRSS,
			input: `
			<?xml version="1.0" encoding="utf-8"?>
			<rss version="2.0">
				<channel>
					<title></title>
					<item>
						<title>Some post</title>
						<guid isPermaLink="false">1</guid>
						<link>link</link>
						<description>
						some description
						</description>
					</item>
				</channel>
			</rss>
			`,
			want: PageSEO{
				HasTitle:       true,
				HasDescription: false,
				HasH1:          false,
				Title:          "",
				Description:    "",
			},
		},
		{
			name:    "rss feed missing title",
			docType: documentTypeRSS,
			input: `
			<?xml version="1.0" encoding="utf-8"?>
			<rss version="2.0">
				<channel>
				</channel>
			</rss>
			`,
			want: PageSEO{
				HasTitle:       false,
				HasDescription: false,
				HasH1:          false,
				Title:          "",
				Description:    "",
			},
		},
		{
			name:    "xml document has title",
			docType: documentTypeXML,
			input: `
			<?xml version="1.0" encoding="UTF-8"?>
			<title>
				XML-document
			</title>
			`,
			want: PageSEO{
				HasTitle:       true,
				HasDescription: false,
				HasH1:          false,
				Title:          "XML-document",
				Description:    "",
			},
		},
		{
			name:    "xml document has empty title",
			docType: documentTypeXML,
			input: `
			<?xml version="1.0" encoding="UTF-8"?>
			<title>
			</title>
			`,
			want: PageSEO{
				HasTitle:       true,
				HasDescription: false,
				HasH1:          false,
				Title:          "",
				Description:    "",
			},
		},
		{
			name:    "xml document has multiple titles",
			docType: documentTypeXML,
			input: `
			<?xml version="1.0" encoding="UTF-8"?>
			<title>Title 1</title>
			<title>Title 2</title>
			`,
			want: PageSEO{
				HasTitle:       true,
				HasDescription: false,
				HasH1:          false,
				Title:          "Title 1",
				Description:    "",
			},
		},
		{
			name:    "xml document missing title",
			docType: documentTypeXML,
			input: `
			<?xml version="1.0" encoding="UTF-8"?>
			`,
			want: PageSEO{
				HasTitle:       false,
				HasDescription: false,
				HasH1:          false,
				Title:          "",
				Description:    "",
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			r := strings.NewReader(tc.input)

			doc, err := goquery.NewDocumentFromReader(r)
			require.NoError(t, err)

			got := analyzeSEO(doc, tc.docType)

			require.Equal(t, tc.want, got)
		})
	}
}
