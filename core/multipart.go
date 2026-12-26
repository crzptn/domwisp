package core

import (
	"errors"
	"mime/multipart"
	"net/textproto"
	"strings"

	"golang.org/x/net/http/httpguts"
)

var partEscape = strings.NewReplacer("\r", "%0D", "\n", "%0A", "\"", "%22")
var lineBreaks = strings.NewReplacer("\r\n", "\r\n", "\r", "\r\n", "\n", "\r\n")

type formBuffer struct {
	strings.Builder
	limit int64
}

func (b *formBuffer) Write(data []byte) (int, error) {
	if int64(len(data)) > b.limit-int64(b.Len()) {
		return 0, errors.New("multipart fields and headers exceed 2 MiB")
	}
	return b.Builder.Write(data)
}

func multipartBody(fields []formField, remaining int64) (string, string, error) {
	buf := formBuffer{limit: maxBody}
	w := multipart.NewWriter(&buf)
	for _, field := range fields {
		disposition := `form-data; name="` + partEscape.Replace(field.Name) + `"`
		headers := make(textproto.MIMEHeader)
		if field.File {
			remaining -= int64(len(field.Data))
			if remaining < 0 {
				return "", "", errUploadSize
			}
			buf.limit += int64(len(field.Data))
			disposition += `; filename="` + partEscape.Replace(field.Filename) + `"`
			kind := field.Type
			if kind == "" || !httpguts.ValidHeaderFieldValue(kind) {
				kind = "application/octet-stream"
			}
			headers.Set("Content-Type", kind)
		}
		headers.Set("Content-Disposition", disposition)
		part, err := w.CreatePart(headers)
		if err != nil {
			return "", "", err
		}
		data := field.Data
		if !field.File {
			data = []byte(lineBreaks.Replace(field.Value))
		}
		if _, err := part.Write(data); err != nil {
			return "", "", err
		}
	}
	if err := w.Close(); err != nil {
		return "", "", err
	}
	return buf.String(), w.FormDataContentType(), nil
}
