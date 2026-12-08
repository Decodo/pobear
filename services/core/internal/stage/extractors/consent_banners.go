package extractors

import (
	"strings"

	"github.com/andybalholm/cascadia"
)

// Containers of known consent managers only. Generic names like #cookie-notice
// or [id*=cookie] also match real content.
var consentBanners = cascadia.MustCompile(strings.Join([]string{
	"#CybotCookiebotDialog", "#CybotCookiebotDialogBodyUnderlay", "#CybotCookiebotDialogWrapper", // Cookiebot
	"#onetrust-consent-sdk", "#onetrust-banner-sdk", "#onetrust-pc-sdk", ".onetrust-pc-dark-filter", "#optanon", // OneTrust
	"#didomi-host", "#didomi-notice", ".didomi-notice-banner", // Didomi
	"#cookie-law-info-bar", "#cookie-law-info-again", ".cli-modal-backdrop", ".wt-cli-cookie-bar-container", ".cli-bar-popup", // Cookie Law Info
	".cky-overlay", ".cky-consent-container", ".cky-modal-backdrop", ".cky-preference-center", // CookieYes
	"#tarteaucitronRoot", "#tarteaucitronAlertBig", "#tarteaucitron-root", "#tarteaucitron-overlay", // tarteaucitron
	"#klaro", ".klaro", // Klaro
	"#cmplz-cookiebanner-container",                           // Complianz
	"#moove_gdpr_cookie_info_bar", "#moove_gdpr_cookie_modal", // Moove GDPR
	`div[data-widget="ph-cookie-popup-v2"]`,    // Phenom
	"#consent_blackbar", ".truste_box_overlay", // TrustArc
	".osano-cm-window",                        // Osano
	"#pandectes-banner", "#pd-cp-preferences", // Pandectes
	"#lanyard_root",                       // Ketch
	".dg-consent-banner",                  // DataGrail
	"#termly-code-snippet-support",        // Termly
	"#usercentrics-cmp-ui",                // Usercentrics
	"#qc-cmp2-container", "#qc-cmp2-main", // Quantcast Choice
	"#iubenda-cs-banner",                     // Iubenda
	".fc-consent-root",                       // Google Funding Choices
	`.cc-window[aria-label="cookieconsent"]`, // cookieconsent
	"#cookie-notice:has(#cn-accept-cookie)",  // Cookie Notice
}, ", "))
