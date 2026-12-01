package request

import (
	"path/filepath"
	"strings"
)

// multipartRow is one authored multipart field as code generation sees it.
// File rows carry a path and its base name; no file is opened.
type multipartRow struct {
	Name        string
	Value       string
	Filename    string
	ContentType string
	File        bool
}

// isMultipart reports whether the prepared request has an authored multipart
// body. A text-only multipart body is also encoded into Body, but generators
// read the rows instead so their output does not depend on the encoder's
// random boundary.
func isMultipart(req *Prepared) bool {
	return req.BodyMode == "Multipart"
}

func multipartRows(req *Prepared) []multipartRow {
	rows := make([]multipartRow, 0, len(req.Form))
	for _, field := range req.Form {
		row := multipartRow{Name: field.Name, Value: field.Value, File: field.File, ContentType: field.ContentType}
		if field.File {
			row.Filename = filepath.Base(field.Value)
		}
		rows = append(rows, row)
	}
	return rows
}

// CurlFormArgument is one cURL form option: Flag is --form or --form-string,
// and Value is the argument after it, already quoted per curl's -F rules.
type CurlFormArgument struct {
	Flag  string
	Value string
}

// CurlFormArguments writes the authored multipart rows as cURL options, in
// order. A text value that curl's quoted form would misread (a quote,
// semicolon, backslash, newline, or a leading @ or <) uses --form-string;
// other text uses --form name="value". File rows use --form name=@"path".
// A part type that is neither Auto nor application/octet-stream adds curl's
// ;type= modifier, so a copied command sends the type the app sends. This
// never reads a file.
func CurlFormArguments(form []Field) []CurlFormArgument {
	args := make([]CurlFormArgument, 0, len(form))
	for _, field := range form {
		typeModifier := ""
		if field.ContentType != "" && !strings.EqualFold(field.ContentType, "application/octet-stream") {
			typeModifier = ";type=" + field.ContentType
		}
		if field.File {
			args = append(args, CurlFormArgument{Flag: "--form", Value: field.Name + `=@"` + curlFormEscape(field.Value) + `"` + typeModifier})
			continue
		}
		if typeModifier != "" || !curlFormNeedsString(field.Value) {
			args = append(args, CurlFormArgument{Flag: "--form", Value: field.Name + `="` + curlFormEscape(field.Value) + `"` + typeModifier})
			continue
		}
		args = append(args, CurlFormArgument{Flag: "--form-string", Value: field.Name + "=" + field.Value})
	}
	return args
}

// multipartDisposition is the part's Content-Disposition value, escaped the
// way the body encoder escapes it.
func multipartDisposition(row multipartRow) string {
	value := `form-data; name="` + escapeMultipartHeader(row.Name) + `"`
	if row.File {
		value += `; filename="` + escapeMultipartHeader(row.Filename) + `"`
	}
	return value
}

func curlFormNeedsString(value string) bool {
	return strings.ContainsAny(value, "\";\\\r\n") || strings.HasPrefix(value, "@") || strings.HasPrefix(value, "<")
}

func curlFormEscape(value string) string {
	return strings.NewReplacer("\\", "\\\\", `"`, `\"`).Replace(value)
}
