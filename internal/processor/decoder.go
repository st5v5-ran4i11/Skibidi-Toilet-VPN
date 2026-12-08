package processor

import (
	"encoding/base64"
	"strings"
)

// DecodeSubscription пытается определить,
// является ли вход уже текстом или base64
func DecodeSubscription(
	input string,
) string {

	input = strings.TrimSpace(input)

	if input == "" {

		return ""

	}

	// Если уже есть протоколы -
	// декодировать не нужно

	if containsProtocol(input) {

		return input

	}

	decoded, ok := decodeBase64(input)

	if !ok {

		return input

	}

	if containsProtocol(decoded) {

		return decoded

	}

	return input

}

// decodeBase64 поддерживает:
// StdEncoding
// RawStdEncoding
// URLEncoding
// RawURLEncoding
func decodeBase64(
	input string,
) (string, bool) {

	decoders := []*base64.Encoding{

		base64.StdEncoding,

		base64.RawStdEncoding,

		base64.URLEncoding,

		base64.RawURLEncoding,
	}

	for _, decoder := range decoders {

		data, err := decoder.DecodeString(
			cleanBase64(input),
		)

		if err != nil {

			continue

		}

		result := string(data)

		if result != "" {

			return result, true

		}

	}

	return "", false

}

// cleanBase64 убирает мусор,
// который часто встречается в подписках
func cleanBase64(
	input string,
) string {

	input = strings.TrimSpace(
		input,
	)

	input = strings.ReplaceAll(
		input,
		"\n",
		"",
	)

	input = strings.ReplaceAll(
		input,
		"\r",
		"",
	)

	// добавляем padding если нужно

	switch len(input) % 4 {

	case 2:

		input += "=="

	case 3:

		input += "="

	}

	return input

}

func containsProtocol(
	text string,
) bool {

	text = strings.ToLower(
		text,
	)

	protocols := []string{

		"vless://",

		"vmess://",

		"trojan://",

		"ss://",

		"hysteria://",

		"hysteria2://",

		"tuic://",
	}

	for _, p := range protocols {

		if strings.Contains(
			text,
			p,
		) {

			return true

		}

	}

	return false

}
