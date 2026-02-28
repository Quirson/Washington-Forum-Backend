package mailer

import (
	"fmt"
	"net/smtp"
	"os"
	"strconv"
	"strings"
	"time"
)

type Mailer struct {
	Host    string
	Port    int
	User    string
	Pass    string
	From    string
	ReplyTo string
	Brand   BrandConfig
}

type BrandConfig struct {
	Name       string
	LogoURL    string
	SiteURL    string
	DiscordURL string
	Accent     string
}

func NewFromEnv() (*Mailer, error) {
	host := strings.TrimSpace(os.Getenv("SMTP_HOST"))
	portStr := strings.TrimSpace(os.Getenv("SMTP_PORT"))
	user := strings.TrimSpace(os.Getenv("SMTP_USER"))
	pass := strings.TrimSpace(os.Getenv("SMTP_PASS"))
	from := strings.TrimSpace(os.Getenv("MAIL_FROM"))

	if host == "" || portStr == "" || user == "" || pass == "" || from == "" {
		return nil, fmt.Errorf("missing SMTP env vars (SMTP_HOST/SMTP_PORT/SMTP_USER/SMTP_PASS/MAIL_FROM)")
	}

	port, err := strconv.Atoi(portStr)
	if err != nil {
		return nil, fmt.Errorf("invalid SMTP_PORT: %v", err)
	}

	brand := BrandConfig{
		Name:       pickEnv("BRAND_NAME", "Washington Gaming"),
		LogoURL:    strings.TrimSpace(os.Getenv("BRAND_LOGO_URL")),
		SiteURL:    pickEnv("BRAND_SITE_URL", ""),
		DiscordURL: pickEnv("BRAND_DISCORD_URL", ""),
		Accent:     pickEnv("BRAND_ACCENT", "#0ea5e9"),
	}

	replyTo := strings.TrimSpace(os.Getenv("MAIL_REPLY_TO")) // opcional

	return &Mailer{
		Host:    host,
		Port:    port,
		User:    user,
		Pass:    pass,
		From:    from,
		ReplyTo: replyTo,
		Brand:   brand,
	}, nil
}

func (m *Mailer) SendHTML(to, subject, html string) error {
	addr := fmt.Sprintf("%s:%d", m.Host, m.Port)
	auth := smtp.PlainAuth("", m.User, m.Pass, m.Host)

	fromEmail := extractEmail(m.From)

	// Headers mais compatíveis (Gmail/Outlook)
	headers := make(map[string]string)
	headers["From"] = m.From
	headers["To"] = to
	headers["Subject"] = subject
	headers["MIME-Version"] = "1.0"
	headers["Content-Type"] = `text/html; charset="UTF-8"`
	headers["Date"] = time.Now().Format(time.RFC1123Z)

	// Opcional: Reply-To
	if strings.TrimSpace(m.ReplyTo) != "" {
		headers["Reply-To"] = m.ReplyTo
	}

	// Montar mensagem
	msg := ""
	for k, v := range headers {
		msg += fmt.Sprintf("%s: %s\r\n", k, v)
	}
	msg += "\r\n" + html

	return smtp.SendMail(addr, auth, fromEmail, []string{to}, []byte(msg))
}

func BuildVerifyEmailHTML(username, verifyLink string, brand BrandConfig) string {
	return buildEmailTemplate(emailTemplateData{
		Title:      "Verify your email",
		Preheader:  "Verify your email to activate your account.",
		Greeting:   fmt.Sprintf("Hi <b>%s</b>,", escapeHTML(username)),
		Body:       "Welcome to our community! Please confirm your email address to activate your account.",
		ButtonText: "Verify Email",
		ButtonURL:  verifyLink,
		Note:       "If you didn’t create this account, you can safely ignore this email.",
		SmallLink:  verifyLink,
		Brand:      brand,
	})
}

func BuildResetPasswordHTML(username, resetLink string, brand BrandConfig) string {
	return buildEmailTemplate(emailTemplateData{
		Title:      "Reset your password",
		Preheader:  "Use the button to reset your password.",
		Greeting:   fmt.Sprintf("Hi <b>%s</b>,", escapeHTML(username)),
		Body:       "We received a request to reset your password. Click the button below to set a new one.",
		ButtonText: "Reset Password",
		ButtonURL:  resetLink,
		Note:       "If you didn’t request this, ignore this email. Your password will stay the same.",
		SmallLink:  resetLink,
		Brand:      brand,
	})
}

// ========== TEMPLATE ENGINE (inline CSS email-safe) ==========

type emailTemplateData struct {
	Title      string
	Preheader  string
	Greeting   string
	Body       string
	ButtonText string
	ButtonURL  string
	SmallLink  string
	Note       string
	Brand      BrandConfig
}

func buildEmailTemplate(d emailTemplateData) string {
	accent := d.Brand.Accent
	if accent == "" {
		accent = "#0ea5e9"
	}

	logoBlock := ""
	if strings.TrimSpace(d.Brand.LogoURL) != "" {
		logoBlock = fmt.Sprintf(`
			<img src="%s" width="52" height="52" alt="%s" style="display:block;border:0;outline:none;text-decoration:none;border-radius:14px;">
		`, d.Brand.LogoURL, escapeHTML(d.Brand.Name))
	}

	siteLink := ""
	if strings.TrimSpace(d.Brand.SiteURL) != "" {
		siteLink = fmt.Sprintf(`<a href="%s" style="color:#9ea0aa;text-decoration:none">Website</a>`, d.Brand.SiteURL)
	}

	discordLink := ""
	if strings.TrimSpace(d.Brand.DiscordURL) != "" {
		discordLink = fmt.Sprintf(`<a href="%s" style="color:#9ea0aa;text-decoration:none">Discord</a>`, d.Brand.DiscordURL)
	}

	footerLinks := strings.TrimSpace(strings.Join(filterEmpty([]string{siteLink, discordLink}), " &nbsp;•&nbsp; "))
	if footerLinks != "" {
		footerLinks = `<div style="margin-top:10px;font-size:12px;color:#9ea0aa">` + footerLinks + `</div>`
	}

	// Preheader invisível (melhora a preview do email)
	preheader := fmt.Sprintf(`
		<div style="display:none;max-height:0;overflow:hidden;opacity:0;color:transparent;">
			%s
		</div>
	`, escapeHTML(d.Preheader))

	return fmt.Sprintf(`<!doctype html>
<html>
  <body style="margin:0;padding:0;background:#0b0b10;">
    %s
    <table role="presentation" width="100%%" cellspacing="0" cellpadding="0" border="0" style="background:#0b0b10;padding:24px 12px;">
      <tr>
        <td align="center">
          <table role="presentation" width="600" cellspacing="0" cellpadding="0" border="0" style="max-width:600px;width:100%%;">
            <tr>
              <td style="padding:10px 8px 18px 8px;">
                <table role="presentation" width="100%%" cellspacing="0" cellpadding="0" border="0">
                  <tr>
                    <td width="64" valign="middle">
                      %s
                    </td>
                    <td valign="middle" style="padding-left:12px;">
                      <div style="font-family:Arial,Helvetica,sans-serif;color:#ffffff;font-weight:800;letter-spacing:0.6px;font-size:18px;">
                        %s
                      </div>
                      <div style="font-family:Arial,Helvetica,sans-serif;color:#9ea0aa;font-size:12px;margin-top:2px;">
                        Security Notification
                      </div>
                    </td>
                  </tr>
                </table>
              </td>
            </tr>

            <tr>
              <td style="background:#14141a;border:1px solid rgba(255,255,255,.10);border-radius:16px;padding:24px 22px;">
                <div style="font-family:Arial,Helvetica,sans-serif;color:#ffffff;font-size:22px;font-weight:800;margin:0 0 10px 0;">
                  %s
                </div>

                <div style="font-family:Arial,Helvetica,sans-serif;color:#cfcfd6;font-size:14px;line-height:1.6;margin:0 0 14px 0;">
                  %s
                </div>

                <div style="font-family:Arial,Helvetica,sans-serif;color:#cfcfd6;font-size:14px;line-height:1.6;margin:0 0 18px 0;">
                  %s
                </div>

                <div style="margin:18px 0 18px 0;">
                  <a href="%s"
                     style="display:inline-block;background:%s;color:#ffffff;text-decoration:none;padding:13px 18px;border-radius:12px;font-family:Arial,Helvetica,sans-serif;font-weight:800;font-size:14px;">
                    %s
                  </a>
                </div>

                <div style="font-family:Arial,Helvetica,sans-serif;color:#9ea0aa;font-size:12px;line-height:1.6;">
                  If the button doesn’t work, copy and paste this link:
                  <div style="margin-top:6px;word-break:break-all;">
                    <a href="%s" style="color:%s;text-decoration:none;">%s</a>
                  </div>
                </div>

                <div style="margin-top:18px;padding-top:16px;border-top:1px solid rgba(255,255,255,.10);
                            font-family:Arial,Helvetica,sans-serif;color:#9ea0aa;font-size:12px;line-height:1.6;">
                  %s
                </div>
              </td>
            </tr>

            <tr>
              <td style="padding:16px 8px 0 8px;text-align:center;">
                <div style="font-family:Arial,Helvetica,sans-serif;color:#9ea0aa;font-size:12px;line-height:1.6;">
                  © %d %s. All rights reserved.
                </div>
                %s
              </td>
            </tr>

          </table>
        </td>
      </tr>
    </table>
  </body>
</html>`,
		preheader,
		logoBlock,
		escapeHTML(d.Brand.Name),
		escapeHTML(d.Title),
		d.Greeting,
		escapeHTML(d.Body),
		d.ButtonURL,
		accent,
		escapeHTML(d.ButtonText),
		d.SmallLink,
		accent,
		escapeHTML(d.SmallLink),
		escapeHTML(d.Note),
		time.Now().Year(),
		escapeHTML(d.Brand.Name),
		footerLinks,
	)
}

// ========== helpers ==========

func extractEmail(s string) string {
	s = strings.TrimSpace(s)
	if i := strings.Index(s, "<"); i >= 0 {
		if j := strings.Index(s, ">"); j > i {
			return strings.TrimSpace(s[i+1 : j])
		}
	}
	return s
}

func pickEnv(key, fallback string) string {
	v := strings.TrimSpace(os.Getenv(key))
	if v == "" {
		return fallback
	}
	return v
}

func filterEmpty(items []string) []string {
	out := make([]string, 0, len(items))
	for _, it := range items {
		if strings.TrimSpace(it) != "" {
			out = append(out, it)
		}
	}
	return out
}

// Mini escape (email só precisa do básico)
func escapeHTML(s string) string {
	r := strings.NewReplacer(
		"&", "&amp;",
		"<", "&lt;",
		">", "&gt;",
		`"`, "&quot;",
		"'", "&#39;",
	)
	return r.Replace(s)
}
