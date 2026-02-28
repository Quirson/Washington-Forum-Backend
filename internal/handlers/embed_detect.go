package handlers

import (
	"net/url"
	"strings"
)

func detectEmbedProvider(raw string) (string, bool) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.Host == "" {
		return "", false
	}

	host := strings.ToLower(u.Host)
	host = strings.TrimPrefix(host, "www.")
	host = strings.TrimPrefix(host, "m.")

	switch {
	case host == "youtu.be" || host == "youtube.com":
		return "youtube", true

	case host == "instagram.com":
		// ex: https://www.instagram.com/p/xxxx/
		return "instagram", true

	case host == "tiktok.com":
		// ex: https://www.tiktok.com/@user/video/...
		return "tiktok", true

	case host == "twitch.tv":
		// ex: https://www.twitch.tv/user ou /videos/...
		return "twitch", true
	}

	return "", false
}
