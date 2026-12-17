package codegen

import (
	"bytes"
	"fmt"
	"go/format"
	"strings"

	"github.com/oruby/oruby/ibis/snapshot"
)

// GenerateViews emits ibis_views_gen.go containing compiled, constant-folded
// ibis/view.Template implementations for Ducien's lowered routes.
func GenerateViews(snap *snapshot.Snapshot, pkg string) ([]byte, error) {
	defLoc := snap.App.DefaultLocale
	if defLoc == "" {
		defLoc = "en"
	}
	appName := snap.App.Name
	if appName == "" {
		appName = "Ducien.com"
	}
	brandName := snap.App.BrandName
	if brandName == "" {
		brandName = snap.App.ModuleName
	}
	if brandName == "" {
		brandName = appName
	}
	themeDay := snap.App.BrandThemeDay
	if themeDay == "" {
		themeDay = "winter"
	}
	themeNight := snap.App.BrandThemeNight
	if themeNight == "" {
		themeNight = "night"
	}
	supportEmail := snap.App.BrandSupportEmail
	roadmapURL := snap.App.BrandRoadmapURL
	logoLarge := snap.App.BrandLogoSVG
	logoCrown := strings.Replace(logoLarge, `class="h-8 w-auto text-primary"`, `class="h-6 w-auto text-neutral-content"`, 1)

	// Fold footer in default locale (used by notifications) and per-locale (used by privacy)
	footerHTML := func(loc string) string {
		lic := FoldT(snap, loc, "license", "License")
		pri := FoldT(snap, loc, "pricing", "Pricing")
		con := FoldT(snap, loc, "contact", "Contact")
		return fmt.Sprintf(`<footer class="bg-base text-base-content/65 sticky top-[100vh] mt-10">
  <div class="mx-auto max-w-(--breakpoint-2xl) px-4 md:px-6 lg:px-8 ">
    <div class="flex flex-col items-center border-t border-slate-400/10 md:py-5 md:flex-row-reverse md:justify-between">
        <nav class="hidden md:flex gap-x-6 text-sm" aria-label="quick links">
          <a class="inline-block rounded-lg px-2 py-1 text-sm hover:bg-slate-100 hover:text-slate-900" href="/en/license">%s</a>
          <a href="./docs/index.html" class="inline-block rounded-lg px-2 py-1 text-sm hover:bg-slate-100 hover:text-slate-900">Docs</a>
          <a class="inline-block rounded-lg px-2 py-1 text-sm hover:bg-slate-100 hover:text-slate-900" href="/en/pricing">%s</a>
          <a class="inline-block rounded-lg px-2 py-1 text-sm hover:bg-slate-100 hover:text-slate-900" href="/en/contact">%s</a>

          <a class="group" aria-label="%s on Twitter" href="https://twitter.com">
            <svg aria-hidden="true" class="h-6 w-6 fill-slate-500 group-hover:fill-slate-700">
              <path d="M8.29 20.251c7.547 0 11.675-6.253 11.675-11.675 0-.178 0-.355-.012-.53A8.348 8.348 0 0 0 22 5.92a8.19 8.19 0 0 1-2.357.646 4.118 4.118 0 0 0 1.804-2.27 8.224 8.224 0 0 1-2.605.996 4.107 4.107 0 0 0-6.993 3.743 11.65 11.65 0 0 1-8.457-4.287 4.106 4.106 0 0 0 1.27 5.477A4.073 4.073 0 0 1 2.8 9.713v.052a4.105 4.105 0 0 0 3.292 4.022 4.093 4.093 0 0 1-1.853.07 4.108 4.108 0 0 0 3.834 2.85A8.233 8.233 0 0 1 2 18.407a11.615 11.615 0 0 0 6.29 1.84"></path>
            </svg>
          </a>
          <a class="group" aria-label="%s on GitHub" href="https://github.com">
            <svg aria-hidden="true" class="h-6 w-6 fill-slate-500 group-hover:fill-slate-700">
              <path d="M12 2C6.477 2 2 6.484 2 12.017c0 4.425 2.865 8.18 6.839 9.504.5.092.682-.217.682-.483 0-.237-.008-.868-.013-1.703-2.782.605-3.369-1.343-3.369-1.343-.454-1.158-1.11-1.466-1.11-1.466-.908-.62.069-.608.069-.608 1.003.07 1.531 1.032 1.531 1.032.892 1.53 2.341 1.088 2.91.832.092-.647.35-1.088.636-1.338-2.22-.253-4.555-1.113-4.555-4.951 0-1.093.39-1.988 1.029-2.688-.103-.253-.446-1.272.098-2.65 0 0 .84-.27 2.75 1.026A9.564 9.564 0 0 1 12 6.844a9.59 9.59 0 0 1 2.504.337c1.909-1.296 2.747-1.027 2.747-1.027.546 1.379.202 2.398.1 2.651.64.7 1.028 1.595 1.028 2.688 0 3.848-2.339 4.695-4.566 4.943.359.309.678.92.678 1.855 0 1.338-.012 2.419-.012 2.747 0 .268.18.58.688.482A10.02 10.02 0 0 0 22 12.017C22 6.484 17.522 2 12 2Z"></path>
            </svg>
          </a>
        </nav>
        <p>
          μῆνιν ἄειδε θεὰ
        </p>
        <p class="hidden lg:block mt-6 text-sm md:mt-0">
          Copyright © <!-- -->2028<!-- --> <a href="#" class="link-accent font-semibold no-underline">%s</a>. All rights reserved.
        </p>

        <p class="block lg:hidden mt-3 text-sm md:mt-0">
          ©<!-- -->2028<!-- -->  <a href="#" class="link-secondary font-semibold">%s</a>
        </p>
    </div>
  </div>
</footer>
`, lic, pri, con, appName, appName, appName, appName)
	}

	// Pre-fold privacy strings for "en" (primary) and fallback via map for other supported locales
	privacyIntroRaw := FoldT(snap, "en", "privacy_intro", `This Privacy Policy describes how %{app_name} and %{org_name} ("we", "us", or "our") collect, use, and handle your information when you access our software portal, services, and associated applications.`)
	privacyIntro := strings.ReplaceAll(privacyIntroRaw, "%{app_name}", appName)
	privacyIntro = strings.ReplaceAll(privacyIntro, "%{org_name}", brandName)
	privacyIntroEsc := escHTMLBuild(privacyIntro)

	paddleTag := ""
	if snap.App.PaddleEnabled {
		paddleTag = "      <script src=\"https://cdn.paddle.com/paddle/v2/paddle.js\"></script>\n"
	}

	var b bytes.Buffer
	fmt.Fprintf(&b, "// Code generated by ibis-gen. DO NOT EDIT.\n\npackage %s\n\n", pkg)
	b.WriteString(`import (
	"bytes"
	"strconv"
	"time"

	"github.com/oruby/oruby/ibis/view"
)

// PrivacyPageTemplate renders /:locale/privacy with zero SQL and constant-folded HTML/I18n.
type PrivacyPageTemplate struct {
	Locale    string
	CSRFToken string
	DateStr   string
}

func (t *PrivacyPageTemplate) Render(w *bytes.Buffer) error {
	dateStr := t.DateStr
	if dateStr == "" {
		dateStr = time.Now().UTC().Format("January 02, 2006")
	}
	loc := t.Locale
	if loc == "" {
		loc = "en"
	}
`)
	// Emit fast constant-folded path for loc == "en" (and generic fallback for other locales)
	fmt.Fprintf(&b, "\tw.WriteString(%q)\n", fmt.Sprintf(`<!DOCTYPE html>
<html class="h-full antialiased scroll-smooth" lang="en-us" >
<head>
  <meta charset="utf-8">
  <meta name="viewport" content="width=device-width, initial-scale=1.0, maximum-scale=1.0">
  <meta http-equiv="X-UA-Compatible" content="IE=edge">
  <title>%s - %s</title>
  <meta name="description" content="%s">

    <link rel="icon" href="/favicon.ico" sizes="32x32" />
    <link rel="icon" type="image/svg+xml" href="/icon.svg" />

  `, FoldT(snap, "en", "privacy_policy", "Privacy Policy"), appName, appName))

	b.WriteString("\tview.WriteCSRFMetaTags(w, t.CSRFToken)\n")

	fmt.Fprintf(&b, "\tw.WriteString(%q)\n", fmt.Sprintf(`
  

  
  %s
  %s
</head>
<body class="min-h-full flex flex-col bg-base-100 text-base-content" data-theme="%s">
  
  <!-- Top Public Navbar -->
  <header class="border-b border-base-200 bg-base-100/90 backdrop-blur-md sticky top-0 z-40">
    <div class="mx-auto max-w-5xl px-4 sm:px-6 lg:px-8 h-16 flex items-center justify-between">
      <div class="flex items-center gap-3">
        <a class="flex items-center gap-2 hover:opacity-85 transition focus:outline-none" href="/">
          %s
          <span class="font-bold text-lg tracking-tight text-base-content">%s</span>
</a>      </div>

      <nav class="flex items-center gap-2 sm:gap-4 text-sm font-medium">
        <a class="text-base-content/70 hover:text-base-content px-2 py-1 transition " href="/`+"\"+loc+\""+`/about">%s</a>
        <a class="text-base-content/70 hover:text-base-content px-2 py-1 transition " href="/`+"\"+loc+\""+`/contact">%s</a>
        <a class="text-base-content/70 hover:text-base-content px-2 py-1 transition text-primary font-semibold" href="/`+"\"+loc+\""+`/privacy">%s</a>
        <a class="text-base-content/70 hover:text-base-content px-2 py-1 transition " href="/`+"\"+loc+\""+`/terms">%s</a>
        <div class="ml-2 pl-2 border-l border-base-300">
            <a class="btn btn-primary btn-sm" href="/u/session/new">%s</a>
        </div>
      </nav>
    </div>
  </header>

  <!-- Page Body -->
  <main class="grow mx-auto max-w-4xl w-full px-4 sm:px-6 lg:px-8 py-8 md:py-12">
    
<article class="space-y-6">
  <div class="border-b border-base-200 pb-4">
    <h1 class="text-3xl font-extrabold tracking-tight text-base-content">%s</h1>
    <p class="text-xs text-base-content/60 mt-1">%s: `,
		snap.Assets.ViteStylesheetTag,
		snap.Assets.ViteJavascriptTag,
		themeDay,
		logoLarge,
		appName,
		FoldT(snap, "en", "about", "About"),
		FoldT(snap, "en", "contact", "Contact"),
		FoldT(snap, "en", "privacy", "Privacy"),
		FoldT(snap, "en", "terms", "Terms"),
		FoldT(snap, "en", "sign_in", "Sign In"),
		FoldT(snap, "en", "privacy_policy", "Privacy Policy"),
		FoldT(snap, "en", "last_updated", "Last updated"),
	))
	// Fix the concatenated "+loc+" inside the quoted string above cleanly by writing the segments properly:
	b.Reset()
	fmt.Fprintf(&b, "// Code generated by ibis-gen. DO NOT EDIT.\n\npackage %s\n\n", pkg)
	b.WriteString(`import (
	"bytes"
	"strconv"
	"time"

	"github.com/oruby/oruby/ibis/view"
)

// PrivacyPageTemplate renders /:locale/privacy with zero SQL and constant-folded HTML/I18n.
type PrivacyPageTemplate struct {
	Locale    string
	CSRFToken string
	DateStr   string
}

func (t *PrivacyPageTemplate) Render(w *bytes.Buffer) error {
	dateStr := t.DateStr
	if dateStr == "" {
		dateStr = time.Now().UTC().Format("January 02, 2006")
	}
	loc := t.Locale
	if loc == "" {
		loc = "en"
	}
`)
	p1 := fmt.Sprintf(`<!DOCTYPE html>
<html class="h-full antialiased scroll-smooth" lang="en-us" >
<head>
  <meta charset="utf-8">
  <meta name="viewport" content="width=device-width, initial-scale=1.0, maximum-scale=1.0">
  <meta http-equiv="X-UA-Compatible" content="IE=edge">
  <title>%s - %s</title>
  <meta name="description" content="%s">

    <link rel="icon" href="/favicon.ico" sizes="32x32" />
    <link rel="icon" type="image/svg+xml" href="/icon.svg" />

  `, FoldT(snap, "en", "privacy_policy", "Privacy Policy"), appName, appName)

	p2 := fmt.Sprintf(`
  

  
  %s
  %s
</head>
<body class="min-h-full flex flex-col bg-base-100 text-base-content" data-theme="%s">
  
  <!-- Top Public Navbar -->
  <header class="border-b border-base-200 bg-base-100/90 backdrop-blur-md sticky top-0 z-40">
    <div class="mx-auto max-w-5xl px-4 sm:px-6 lg:px-8 h-16 flex items-center justify-between">
      <div class="flex items-center gap-3">
        <a class="flex items-center gap-2 hover:opacity-85 transition focus:outline-none" href="/">
          %s
          <span class="font-bold text-lg tracking-tight text-base-content">%s</span>
</a>      </div>

      <nav class="flex items-center gap-2 sm:gap-4 text-sm font-medium">
        <a class="text-base-content/70 hover:text-base-content px-2 py-1 transition " href="/`,
		snap.Assets.ViteStylesheetTag,
		snap.Assets.ViteJavascriptTag,
		themeDay,
		logoLarge,
		appName,
	)

	pAbout := fmt.Sprintf(`/about">%s</a>
        <a class="text-base-content/70 hover:text-base-content px-2 py-1 transition " href="/`, FoldT(snap, "en", "about", "About"))
	pContact := fmt.Sprintf(`/contact">%s</a>
        <a class="text-base-content/70 hover:text-base-content px-2 py-1 transition text-primary font-semibold" href="/`, FoldT(snap, "en", "contact", "Contact"))
	pPrivacy := fmt.Sprintf(`/privacy">%s</a>
        <a class="text-base-content/70 hover:text-base-content px-2 py-1 transition " href="/`, FoldT(snap, "en", "privacy", "Privacy"))
	pTerms := fmt.Sprintf(`/terms">%s</a>
        <div class="ml-2 pl-2 border-l border-base-300">
            <a class="btn btn-primary btn-sm" href="/u/session/new">%s</a>
        </div>
      </nav>
    </div>
  </header>

  <!-- Page Body -->
  <main class="grow mx-auto max-w-4xl w-full px-4 sm:px-6 lg:px-8 py-8 md:py-12">
    
<article class="space-y-6">
  <div class="border-b border-base-200 pb-4">
    <h1 class="text-3xl font-extrabold tracking-tight text-base-content">%s</h1>
    <p class="text-xs text-base-content/60 mt-1">%s: `,
		FoldT(snap, "en", "terms", "Terms"),
		FoldT(snap, "en", "sign_in", "Sign In"),
		FoldT(snap, "en", "privacy_policy", "Privacy Policy"),
		FoldT(snap, "en", "last_updated", "Last updated"),
	)

	pBody := fmt.Sprintf(`</p>
  </div>

    <div class="prose max-w-none text-base-content/90 space-y-4 text-sm leading-relaxed">
      <p>
        %s
      </p>

      <h2 class="text-lg font-bold text-base-content mt-6">1. %s</h2>
      <p>
        %s
      </p>
      <ul class="list-disc pl-5 space-y-1">
        <li><strong>Account Details:</strong> Your name, email address, password hash, and assigned role within the organization.</li>
        <li><strong>Log & Session Data:</strong> Browser user agent, IP address, and session timestamps required for account security and token verification.</li>
        <li><strong>Business Records:</strong> Data, documents, and assets you enter into the application during authorized usage.</li>
      </ul>

      <h2 class="text-lg font-bold text-base-content mt-6">2. %s</h2>
      <p>
        %s
      </p>

      <h2 class="text-lg font-bold text-base-content mt-6">3. %s</h2>
      <p>
        %s
      </p>

      <h2 class="text-lg font-bold text-base-content mt-6">4. %s</h2>
      <p>
        %s
        <strong class="font-mono text-primary">%s</strong>.
      </p>
    </div>
</article>

  </main>

  <!-- Footer -->
  %s

</body>
</html>
`,
		privacyIntroEsc,
		FoldT(snap, "en", "information_we_collect", "Information We Collect"),
		FoldT(snap, "en", "information_collect_desc", "We collect information necessary to provide authentication, workspace access, and business services:"),
		FoldT(snap, "en", "how_we_use_info", "How We Use Information"),
		FoldT(snap, "en", "how_use_desc", "Information is processed strictly to maintain user authentication, secure organization data, generate system audit logs, and provide essential portal functionality."),
		FoldT(snap, "en", "data_security_retention", "Data Security and Retention"),
		FoldT(snap, "en", "data_security_desc", "We apply industry-standard physical, technical, and administrative safeguards to protect your personal data against unauthorized access, loss, or misuse. Data is retained for as long as your organization account remains active."),
		FoldT(snap, "en", "contact_us_title", "Contact Information"),
		FoldT(snap, "en", "privacy_contact_desc", "If you have questions regarding this Privacy Policy or wish to exercise your data protection rights, please contact our support team at:"),
		supportEmail,
		footerHTML("en"),
	)

	fmt.Fprintf(&b, "\tw.WriteString(%q)\n", p1)
	b.WriteString("\tview.WriteCSRFMetaTags(w, t.CSRFToken)\n")
	fmt.Fprintf(&b, "\tw.WriteString(%q)\n", p2)
	b.WriteString("\tw.WriteString(loc)\n")
	fmt.Fprintf(&b, "\tw.WriteString(%q)\n", pAbout)
	b.WriteString("\tw.WriteString(loc)\n")
	fmt.Fprintf(&b, "\tw.WriteString(%q)\n", pContact)
	b.WriteString("\tw.WriteString(loc)\n")
	fmt.Fprintf(&b, "\tw.WriteString(%q)\n", pPrivacy)
	b.WriteString("\tw.WriteString(loc)\n")
	fmt.Fprintf(&b, "\tw.WriteString(%q)\n", pTerms)
	b.WriteString("\tw.WriteString(dateStr)\n")
	fmt.Fprintf(&b, "\tw.WriteString(%q)\n", pBody)
	b.WriteString("\treturn nil\n}\n\n")

	// NotificationsIndexTemplate (default locale = defLoc)
	nHead1 := fmt.Sprintf(`<!DOCTYPE html>
<html lang="en" class="h-full antialiased scroll-smooth" data-theme="%s" >
  <head>
    <meta charset="utf-8">
    <meta name="viewport" content="width=device-width, initial-scale=1.0, viewport-fit=cover">
    <meta http-equiv="X-UA-Compatible" content="ie=edge">
    <title>%s</title>
    <meta name="description" content="%s">
    <meta name="apple-mobile-web-app-capable" content="yes">
    <meta name="mobile-web-app-capable" content="yes">
    <meta name="apple-mobile-web-app-status-bar-style" content="black-translucent">
    <meta name="apple-mobile-web-app-title" content="%s">
    <meta name="application-name" content="%s">
    <meta name="theme-color" content="#f7ecfd">
      <link rel="icon" href="/favicon.ico" sizes="32x32" />
      <link rel="icon" type="image/svg+xml" href="/icon.svg" />
    <link rel="apple-touch-icon" sizes="180x180" href="/i/apple-touch-icon-180x180.png" />
    `, themeDay, appName, appName, appName, appName)

	nHead2 := fmt.Sprintf(`
    
    
    <link rel="stylesheet" href="https://rsms.me/inter/inter.css"  />
    
    %s
%s    %s
    <meta name="turbo-prefetch" content="false">
  </head>

  <body class="h-full bg-base" data-number-delimiter="." data-number-separator=",">
    
    <div class="pb-32">
      <header class="bg-neutral">
  <div class=" mx-auto max-w-(--breakpoint-2xl) xs:px-2 sm:px-6 lg:px-6">
    <div class="navbar min-h-2 p-0.5 bg-neutral text-neutral-content shadow-sm">
      <div class="navbar-start">
        <div class="dropdown dropdown-start">
          <div class="btn btn-ghost hover:!bg-black/15 hover:!border-white/10 border border-transparent" tabindex="0" role="button" id="app-menu-button" aria-haspopup="true" aria-expanded="false">
            <span class="sr-only">%s</span>
            %s
            <span class="text-xl font-bold text-neutral-content">%s</span>
          </div>
          <ul tabindex="-1" class="menu menu-sm dropdown-content bg-base-100 text-base-content rounded-box border border-base-content/10 !z-50 mt-3 w-52 p-2 shadow">
            <li><a href="/">%s</a></li>
            <li><a>Portfolio</a></li>
            <li class="items-start">
                <a class="" href="%s">
                  <svg xmlns="http://www.w3.org/2000/svg" class="size-4" viewBox="0 0 24 24" stroke-width="2" stroke="currentColor" fill="none" stroke-linecap="round" stroke-linejoin="round">
                    <path stroke="none" d="M0 0h24v24H0z" fill="none"></path>
                    <path d="M4 19l4 -14"></path>
                    <path d="M16 5l4 14"></path>
                    <path d="M12 8v-2"></path>
                    <path d="M12 13v-2"></path>
                    <path d="M12 18v-2"></path>
                  </svg>&nbsp;
                  %s
</a>            </li>
            <li class="items-start">
                <a class="" href="mailto:%s">
                  <svg xmlns="http://www.w3.org/2000/svg" class="size-4" viewBox="0 0 24 24" stroke-width="2" stroke="currentColor" fill="none" stroke-linecap="round" stroke-linejoin="round">
                    <path stroke="none" d="M0 0h24v24H0z" fill="none"></path>
                    <path d="M12 17.75l-6.172 3.245l1.179 -6.873l-5 -4.867l6.9 -1l3.086 -6.253l3.086 6.253l6.9 1l-5 4.867l1.179 6.873z"></path>
                  </svg>&nbsp;
                  %s
</a>            </li>
            <li><a>About</a></li>
          </ul>
        </div>
      </div>
      <div class="navbar-center hidden lg:flex">
          <a class="btn btn-ghost btn-sm text-neutral-content/70 hover:text-neutral-content hover:!bg-black/15 hover:!border-white/10 border border-transparent" href="/#features">Features</a>
          <a class="btn btn-ghost btn-sm text-neutral-content/70 hover:text-neutral-content hover:!bg-black/15 hover:!border-white/10 border border-transparent" href="/#testimonials">Testimonials</a>
          <a class="btn btn-ghost btn-sm text-neutral-content/70 hover:text-neutral-content hover:!bg-black/15 hover:!border-white/10 border border-transparent" href="/en/pricing">%s</a>
      </div>
      <div class="navbar-end">
  <!--      <button class="btn btn-ghost btn-circle">-->
  <!--        <svg xmlns="http://www.w3.org/2000/svg" class="h-5 w-5" fill="none" viewBox="0 0 24 24" stroke="currentColor"> <path stroke-linecap="round" stroke-linejoin="round" stroke-width="2" d="M21 21l-6-6m2-5a7 7 0 11-14 0 7 7 0 0114 0z" /> </svg>-->
  <!--      </button>-->

          <label class="swap swap-rotate btn btn-ghost btn-circle hover:!bg-black/15 hover:!border-white/10 border border-transparent text-neutral-content" data-controller="theme" data-theme-day-value="%s" data-theme-night-value="%s">
            <!-- this hidden checkbox controls the state -->
            <input type="checkbox" class="theme-controller" value="%s" data-theme-target="checkbox" data-action="change->theme#toggle" />
            <!-- sun icon -->
            <svg class="swap-off size-6 fill-current" xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24">
              <path d="M5.64,17l-.71.71a1,1,0,0,0,0,1.41,1,1,0,0,0,1.41,0l.71-.71A1,1,0,0,0,5.64,17ZM5,12a1,1,0,0,0-1-1H3a1,1,0,0,0,0,2H4A1,1,0,0,0,5,12Zm7-7a1,1,0,0,0,1-1V3a1,1,0,0,0-2,0V4A1,1,0,0,0,12,5ZM5.64,7.05a1,1,0,0,0,.7.29,1,1,0,0,0,.71-.29,1,1,0,0,0,0-1.41l-.71-.71A1,1,0,0,0,4.93,6.34Zm12,.29a1,1,0,0,0,.7-.29l.71-.71a1,1,0,1,0-1.41-1.41L17,5.64a1,1,0,0,0,0,1.41A1,1,0,0,0,17.66,7.34ZM21,11H20a1,1,0,0,0,0,2h1a1,1,0,0,0,0-2Zm-9,8a1,1,0,0,0-1,1v1a1,1,0,0,0,2,0V20A1,1,0,0,0,12,19ZM18.36,17A1,1,0,0,0,17,18.36l.71.71a1,1,0,0,0,1.41,0,1,1,0,0,0,0-1.41ZM12,6.5A5.5,5.5,0,1,0,17.5,12,5.51,5.51,0,0,0,12,6.5Zm0,9A3.5,3.5,0,1,1,15.5,12,3.5,3.5,0,0,1,12,15.5Z" />
            </svg>
            <!-- moon icon -->
            <svg class="swap-on size-6 fill-current" xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24">
              <path d="M21.64,13a1,1,0,0,0-1.05-.14,8.05,8.05,0,0,1-3.37.73A8.15,8.15,0,0,1,9.08,5.49a8.59,8.59,0,0,1,.25-2A1,1,0,0,0,8,2.36,10.14,10.14,0,1,0,22,14.05,1,1,0,0,0,21.64,13Zm-9.5,6.69A8.14,8.14,0,0,1,7.08,5.22v.27A10.15,10.15,0,0,0,17.22,15.63a9.79,9.79,0,0,0,2.1-.22A8.11,8.11,0,0,1,12.14,19.73Z" />
            </svg>
          </label>

          <div class="dropdown dropdown-end" data-controller="notifications"
               data-notifications-project-value="">
            <button type="button" id="notifications-button" aria-haspopup="true" aria-label="%s"
                    class="btn btn-ghost btn-circle hover:!bg-black/15 hover:!border-white/10 border border-transparent"
                    data-action="click->notifications#loadNotifications">
              <span class="sr-only">%s</span>
              <span class="indicator">
                <svg xmlns="http://www.w3.org/2000/svg" class="h-5 w-5 text-neutral-content" fill="none" viewBox="0 0 24 24" stroke="currentColor"> <path stroke-linecap="round" stroke-linejoin="round" stroke-width="2" d="M15 17h5l-1.405-1.405A2.032 2.032 0 0118 14.158V11a6.002 6.002 0 00-4-5.659V5a2 2 0 10-4 0v.341C7.67 6.165 6 8.388 6 11v3.159c0 .538-.214 1.055-.595 1.436L4 17h5m6 0v1a3 3 0 11-6 0v-1m6 0H9" /> </svg>
`,
		snap.Assets.ViteStylesheetTag,
		paddleTag,
		snap.Assets.ViteJavascriptTag,
		appName,
		logoCrown,
		appName,
		FoldT(snap, defLoc, "homepage", "Homepage"),
		roadmapURL,
		FoldT(snap, defLoc, "product_roadmap", "Product Roadmap"),
		supportEmail,
		FoldT(snap, defLoc, "suggest_a_feature", "Suggest a Feature"),
		FoldT(snap, defLoc, "pricing", "Pricing"),
		themeDay,
		themeNight,
		themeNight,
		FoldT(snap, defLoc, "notifications", "Notifications"),
		FoldT(snap, defLoc, "notifications", "Notifications"),
	)

	nNotifMenu := fmt.Sprintf(`              </span>
            </button>
            <div tabindex="-1" data-notifications-target="menu"
                 class="dropdown-content bg-base-100 text-base-content rounded-box border border-base-content/10 !z-50 mt-3 w-80 p-2 shadow" role="menu" aria-orientation="vertical" aria-labelledby="notifications-button">
              <div class="px-4 py-2" role="none">
                <a class="block truncate text-sm text-center font-medium hover:link" href="/n">%s</a>
              </div>
              <div class="py-1" role="none" data-notifications-target="list">
              </div>
            </div>
          </div>

          <div class="dropdown dropdown-end">
            <div tabindex="0" role="button" id="user-menu-button" class="btn btn-ghost btn-circle hover:!bg-black/15 hover:!border-white/10 border border-transparent">
              <span class="sr-only">Open user menu</span>
              <span class="relative inline-flex h-8 w-8 items-center justify-center">
                <svg xmlns="http://www.w3.org/2000/svg" fill="none" viewBox="0 0 24 24" stroke-width="1.5" stroke="currentColor" class="size-6 text-neutral-content" aria-hidden="true">
                  <path stroke-linecap="round" stroke-linejoin="round" d="M15.75 6a3.75 3.75 0 1 1-7.5 0 3.75 3.75 0 0 1 7.5 0ZM4.501 20.118a7.5 7.5 0 0 1 14.998 0A17.933 17.933 0 0 1 12 21.75c-2.676 0-5.216-.584-7.499-1.632Z" />
                </svg>
              </span>
            </div>
            <ul tabindex="-1"
                class="menu menu-md dropdown-content bg-base-100 text-base-content rounded-box border border-base-content/10 !z-50 mt-3 w-52 p-2 shadow">
              <li>
                <div class="flex flex-col" role="none">
                  <div class="text-sm font-medium text-center" role="none">`, FoldT(snap, defLoc, "notifications", "Notifications"))

	b.WriteString(`// NotificationsIndexTemplate renders /u/notifications with typed Go models + constant-folded HTML/I18n.
type NotificationsIndexTemplate struct {
	CSRFToken  string
	Auth       *IbisAuthContext
	Rows       []IbisNotificationRow
	ReadFilter string
}

func (t *NotificationsIndexTemplate) Render(w *bytes.Buffer) error {
	uidStr := strconv.FormatInt(t.Auth.UserID, 10)
`)
	fmt.Fprintf(&b, "\tw.WriteString(%q)\n", nHead1)
	b.WriteString("\tview.WriteCSRFMetaTags(w, t.CSRFToken)\n")
	fmt.Fprintf(&b, "\tw.WriteString(%q)\n", nHead2)
	b.WriteString("\tif t.Auth.HasUnreadNotifs {\n")
	fmt.Fprintf(&b, "\t\tw.WriteString(%q)\n", "                  <span class=\"badge badge-xs badge-error indicator-item scale-75\"></span>\n")
	b.WriteString("\t}\n")
	fmt.Fprintf(&b, "\tw.WriteString(%q)\n", nNotifMenu)
	b.WriteString("\tview.WriteEscaped(w, t.Auth.UserName)\n")
	fmt.Fprintf(&b, "\tw.WriteString(%q)\n", `</div>
                  <div class="truncate text-sm text-base-content/50" role="none">`)
	b.WriteString("\tview.WriteEscaped(w, t.Auth.UserEmail)\n")
	fmt.Fprintf(&b, "\tw.WriteString(%q)\n", fmt.Sprintf(`</div>
                </div>
              </li>
              <li class="divide" role="none"></li>
              <li><a role="menuitem" href="/u">%s</a></li>
              <li><a role="menuitem" href="/n/tickets">%s</a></li>
              <li><a role="menuitem" href="/n">%s</a></li>
              <li><a role="menuitem" href="/u/registrations/`,
		FoldT(snap, defLoc, "my_projects", "My projects"),
		FoldT(snap, defLoc, "tickets", "Tickets"),
		FoldT(snap, defLoc, "notifications", "Notifications"),
	))
	b.WriteString("\tw.WriteString(uidStr)\n")
	fmt.Fprintf(&b, "\tw.WriteString(%q)\n", fmt.Sprintf(`/edit">%s</a></li>
              <li></li>
              <li><a role="menuitem" href="/o">%s</a></li>
              <li><a role="menuitem" href="/u/billing">%s</a></li>
`,
		FoldT(snap, defLoc, "edit_profile", "Edit profile"),
		FoldT(snap, defLoc, "my_organizations", "My organizations"),
		FoldT(snap, defLoc, "billing", "Billing"),
	))
	b.WriteString("\tif t.Auth.UserSystem {\n")
	fmt.Fprintf(&b, "\t\tw.WriteString(%q)\n", fmt.Sprintf(`                <li class="divide" role="none"></li>
                <li>
                  <a role="menuitem" class="flex items-center justify-between" href="/u/user_approvals">
                    <span>%s</span>
`, FoldT(snap, defLoc, "user_approvals", "User Approvals")))
	b.WriteString("\t\tif t.Auth.PendingApprovalCount > 0 {\n")
	b.WriteString("\t\t\tw.WriteString(`                    <span class=\"badge badge-warning badge-xs\">`)\n")
	b.WriteString("\t\t\tw.WriteString(strconv.FormatInt(t.Auth.PendingApprovalCount, 10))\n")
	b.WriteString("\t\t\tw.WriteString(\"</span>\\n\")\n")
	b.WriteString("\t\t}\n")
	fmt.Fprintf(&b, "\t\tw.WriteString(%q)\n", fmt.Sprintf(`</a>                </li>
                <li>
                  <a role="menuitem" class="flex items-center justify-between" href="/u/users">
                    <span>%s</span>
`, FoldT(snap, defLoc, "user_management", "User Management")))
	b.WriteString("\t\tif t.Auth.LockedUsersCount > 0 {\n")
	b.WriteString("\t\t\tw.WriteString(`                    <span class=\"badge badge-error badge-xs\">`)\n")
	b.WriteString("\t\t\tw.WriteString(strconv.FormatInt(t.Auth.LockedUsersCount, 10))\n")
	b.WriteString("\t\t\tw.WriteString(\"</span>\\n\")\n")
	b.WriteString("\t\t}\n")
	b.WriteString("\t\tw.WriteString(\"</a>                </li>\\n                <li><a role=\\\"menuitem\\\" href=\\\"/a/jobs\\\">Background Jobs</a></li>\\n\")\n")
	b.WriteString("\t} else if t.Auth.HasOwnedOrgs {\n")
	fmt.Fprintf(&b, "\t\tw.WriteString(%q)\n", fmt.Sprintf(`                <li>
                  <a role="menuitem" class="flex items-center justify-between" href="/u/users">
                    <span>%s</span>
`, FoldT(snap, defLoc, "user_management", "User Management")))
	b.WriteString("\t\tif t.Auth.LockedUsersCount > 0 {\n")
	b.WriteString("\t\t\tw.WriteString(`                    <span class=\"badge badge-error badge-xs\">`)\n")
	b.WriteString("\t\t\tw.WriteString(strconv.FormatInt(t.Auth.LockedUsersCount, 10))\n")
	b.WriteString("\t\t\tw.WriteString(\"</span>\\n\")\n")
	b.WriteString("\t\t}\n")
	b.WriteString("\t\tw.WriteString(\"</a>                </li>\\n\")\n")
	b.WriteString("\t}\n")

	fmt.Fprintf(&b, "\tw.WriteString(%q)\n", fmt.Sprintf(`              <li></li>
              <li>
                <a role="menuitem" data-turbo-method="delete" href="/u/session">%s</a>
              </li>
            </ul>
          </div>
      </div>
    </div>
  </div>
</header>

      
        <div class="hidden md:flex justify-between items-center gap-8 mx-auto max-w-(--breakpoint-2xl) px-2 sm:px-6 lg:px-8" >
    <div class="">
      <header class="py-4">
        <div class="mx-auto">
          <h1 id="page-title" class="text-3xl font-bold tracking-tight text-base-content">%s</h1>
          <h5 class="tracking-tight text-base-content/60"></h5>
        </div>
      </header>
    </div>
    
  <div class="flex flex-wrap items-center gap-2">
    <div class="join">
`, FoldT(snap, defLoc, "log_out", "Log out"), FoldT(snap, defLoc, "notifications", "Notifications")))

	b.WriteString(`	allCls, unreadCls, readCls := "btn-active", "", ""
	switch t.ReadFilter {
	case "unread":
		allCls, unreadCls = "", "btn-active"
	case "read":
		allCls, readCls = "", "btn-active"
	}
	w.WriteString("      <a class=\"btn btn-sm join-item " + allCls + "\" href=\"/n\">` + FoldT(snap, defLoc, "all", "All") + `</a>\n")
	w.WriteString("      <a class=\"btn btn-sm join-item " + unreadCls + "\" href=\"/n?read=unread\">` + FoldT(snap, defLoc, "unread", "Unread") + `</a>\n")
	w.WriteString("      <a class=\"btn btn-sm join-item " + readCls + "\" href=\"/n?read=read\">` + FoldT(snap, defLoc, "read", "Read") + `</a>\n")
`)

	fmt.Fprintf(&b, "\tw.WriteString(%q)\n", fmt.Sprintf(`    </div>
    <div class="float-right" data-controller="filter">
  <form class="text-sm mx-auto max-w-xl">
    <label class="input">
      <svg class="h-[1em] opacity-50" xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24">
        <g stroke-linejoin="round" stroke-linecap="round" stroke-width="2.5" fill="none" stroke="currentColor">
          <circle cx="11" cy="11" r="8"></circle>
          <path d="m21 21-4.3-4.3"></path>
        </g>
      </svg>
      <input type="search" class="grow" placeholder="%s" data-filter-target="source" data-action="input->filter#filter" />
      <svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 20 20" fill="currentColor" class="size-5 text-base-content opacity-50 hover:opacity-100 cursor-pointer" data-action="click->filter#clear">
        <path fill-rule="evenodd" d="M10 18a8 8 0 1 0 0-16 8 8 0 0 0 0 16ZM8.28 7.22a.75.75 0 0 0-1.06 1.06L8.94 10l-1.72 1.72a.75.75 0 1 0 1.06 1.06L10 11.06l1.72 1.72a.75.75 0 1 0 1.06-1.06L11.06 10l1.72-1.72a.75.75 0 0 0-1.06-1.06L10 8.94 8.28 7.22Z" clip-rule="evenodd" />
      </svg>
    </label>
    <div class="text-xs text-right text-error-content mr-4 hidden" data-filter-target="feedback"></div>
  </form>
</div>

  </div>

  </div>

    </div>

    <div class="-mt-32">
      <div class="mx-auto max-w-(--breakpoint-2xl) xs:px-2 sm:px-6 lg:px-6">
        <div class="rounded-box bg-base-200 p-2 md:p-2">
          <div class="flex min-h-screen gap-2">
              <aside id="layout-sidebar" class="w-56 hidden md:block flex-none">
                <section aria-labelledby="sidebar" class="island h-full flex flex-col overflow-hidden">
                  <h2 class="sr-only" id="sidebar">%s ></h2>
                  <div class="flex grow flex-col gap-y-5 overflow-y-auto p-3 lg:p-4">
                        <div class="text-center rounded-lg lg:mt-0">
  <div class="pt-4 space-y-4 xl:space-y-6">
      <span class="mx-auto rounded-full bg-base-300 h-16 w-16 md:h-24 md:w-24 xl:w-36 xl:h-36 inline-flex items-center justify-center" role="img" aria-label="`,
		FoldT(snap, defLoc, "filter", "Filter"),
		FoldT(snap, defLoc, "sidebar", "Sidebar"),
	))
	b.WriteString("\tview.WriteEscaped(w, t.Auth.UserName)\n")
	fmt.Fprintf(&b, "\tw.WriteString(%q)\n", `">
        <svg xmlns="http://www.w3.org/2000/svg" fill="none" viewBox="0 0 24 24" stroke-width="1.5" stroke="currentColor" class="size-8 md:size-10 xl:size-16 text-base-content/50">
          <path stroke-linecap="round" stroke-linejoin="round" d="M15.75 6a3.75 3.75 0 1 1-7.5 0 3.75 3.75 0 0 1 7.5 0ZM4.501 20.118a7.5 7.5 0 0 1 14.998 0A17.933 17.933 0 0 1 12 21.75c-2.676 0-5.216-.584-7.499-1.632Z" />
        </svg>
      </span>
    <div class="space-y-2">
      <div class="flex justify-center items-center flex-col text-xs space-y-3 leading-6">
        <h3 class="">`)
	b.WriteString("\tview.WriteEscaped(w, t.Auth.UserName)\n")
	b.WriteString("\tw.WriteString(\"</h3>\\n        <p class=\\\"\\\">@\")\n")
	b.WriteString("\tview.WriteEscaped(w, t.Auth.UserUsername)\n")
	b.WriteString("\tw.WriteString(\"</p>\\n        <p class=\\\"\\\">\\n          <a class=\\\"hover:underline flex flex-row items-center-safe hover:text-primary-500\\\" href=\\\"mailto:\")\n")
	b.WriteString("\tview.WriteEscaped(w, t.Auth.UserEmail)\n")
	b.WriteString("\tw.WriteString(`\">\n            <svg xmlns=\"http://www.w3.org/2000/svg\" class=\"icon me-1\" width=\"14\" height=\"14\" viewBox=\"0 0 24 24\" stroke-width=\"2\" stroke=\"currentColor\" fill=\"none\" stroke-linecap=\"round\" stroke-linejoin=\"round\"><path stroke=\"none\" d=\"M0 0h24v24H0z\" fill=\"none\"></path><rect x=\"3\" y=\"5\" width=\"18\" height=\"14\" rx=\"2\"></rect><polyline points=\"3 7 12 13 21 7\"></polyline></svg>\n            <span class=\"\">`)\n")
	b.WriteString("\tview.WriteEscaped(w, t.Auth.UserEmail)\n")
	fmt.Fprintf(&b, "\tw.WriteString(%q)\n", fmt.Sprintf(`</span>
</a>        </p>
        <div class="flex justify-center mt-5 space-x-5">
        </div>
      </div>
    </div>
  </div>
</div>

<nav class="menu w-full">
  <div class="text-xs font-semibold leading-6 text-gray-400">%s</div>
    <ul role="list" class="menu w-full">
      <li><a href="/o">%s</a></li>
      <li><a href="/u">%s</a></li>
      <li><a href="/n/tickets">%s</a></li>
      <li><a href="/n">%s</a></li>
    </ul>

    <div class="text-xs font-semibold leading-6 text-gray-400">%s</div>
    <ul role="list" class="menu w-full">
      <li><a href="/u/registrations/`,
		FoldT(snap, defLoc, "general", "General"),
		FoldT(snap, defLoc, "my_organizations", "My organizations"),
		FoldT(snap, defLoc, "my_projects", "My projects"),
		FoldT(snap, defLoc, "tickets", "Tickets"),
		FoldT(snap, defLoc, "notifications", "Notifications"),
		FoldT(snap, defLoc, "settings", "Settings"),
	))
	b.WriteString("\tw.WriteString(uidStr)\n")
	fmt.Fprintf(&b, "\tw.WriteString(%q)\n", fmt.Sprintf(`/edit">
        <i class="ti ti-settings-2"></i> %s
</a></li>      <li><a href="/u/billing">
        <i class="ti ti-credit-card"></i> %s
</a></li>      <li><a href="/u/devices">
        <i class="ti ti-device-mobile"></i> %s
</a></li>    </ul>
</nav>


                  </div>
                </section>
              </aside>
            <main class="flex-1 min-w-0">
              

<!-- Right column -->
<div class="grid grid-cols-1 gap-4 lg:col-span-5">
  <section aria-labelledby="details" class="island p-3 md:p-4">
    <h2 class="sr-only" id="details">%s</h2>
    <div class="">
      <ul role="list" id="notifications" class="filter-list my-2 space-y-3">
        `,
		FoldT(snap, defLoc, "profile", "Profile"),
		FoldT(snap, defLoc, "billing", "Billing"),
		FoldT(snap, defLoc, "connected_devices", "Connected devices"),
		FoldT(snap, defLoc, "details", "Details"),
	))

	// Render notification rows if any
	b.WriteString(`	now := time.Now()
	for _, n := range t.Rows {
		idStr := strconv.FormatInt(n.ID, 10)
		w.WriteString("<li class=\"filter-item relative rounded-xl border border-base-300 bg-base-100 p-4 transition-colors hover:bg-base-content/5 focus-within:z-20\" id=\"notification_")
		w.WriteString(idStr)
		w.WriteString("\" data-item-id=\"")
		w.WriteString(idStr)
		w.WriteString("\" data-filter-key=\"")
		view.WriteEscaped(w, n.Description)
		w.WriteString("\"><div class=\"flex items-start gap-3\"><div class=\"relative min-w-0 grow\"><span class=\"")
		if !n.ReadAt.Valid {
			w.WriteString("font-bold ")
		}
		w.WriteString("block truncate\">")
		view.WriteEscaped(w, n.Description)
		w.WriteString("</span><span class=\"block truncate text-xs text-gray-500\">")
		if n.UserName.Valid {
			view.WriteEscaped(w, n.UserName.String)
			w.WriteString(" · ")
		}
		if n.Date.Valid {
			w.WriteString(view.DateAgo(n.Date.Time, now))
		}
		w.WriteString("</span></div></div></li>\n")
	}
`)

	fmt.Fprintf(&b, "\tw.WriteString(%q)\n", fmt.Sprintf(`
      </ul>
      
    </div>
  </section>
</div>
            </main>
          </div>
        </div>
      </div>
    </div>

    %s

    <turbo-frame id="turbo_modal"></turbo-frame>
    <div aria-live="assertive" class="pointer-events-none fixed inset-0 flex items-end px-4 py-8 sm:items-start sm:p-6" >
  <div class="flex w-full flex-col items-center space-y-4 sm:items-end" id="flash-list">
  </div>
</div>


  </body>
</html>
`, footerHTML(defLoc)))

	b.WriteString("\treturn nil\n}\n")
	return format.Source(b.Bytes())
}

func escHTMLBuild(s string) string {
	r := strings.NewReplacer(
		"&", "&amp;",
		"<", "&lt;",
		">", "&gt;",
		`"`, "&quot;",
		"'", "&#39;",
	)
	return r.Replace(s)
}
