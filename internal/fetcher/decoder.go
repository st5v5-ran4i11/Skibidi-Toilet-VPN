package fetcher

import (
	"encoding/base64"
	"strings"
)

func Decode(data []byte) string {
	text := strings.TrimSpace(string(data))

	decoded, err := base64.StdEncoding.DecodeString(text)
	if err != nil {
		decoded, err = base64.RawStdEncoding.DecodeString(text)
		if err != nil {
			return text
		}
	}

	return string(decoded)
}
