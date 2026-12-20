package web

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"

	"github.com/KiloProjects/kilonova"
	"github.com/KiloProjects/kilonova/domain/config"
	"github.com/KiloProjects/kilonova/domain/user"
	"github.com/KiloProjects/kilonova/internal/util"
	"github.com/KiloProjects/kilonova/sudoapi/flags"
	"github.com/KiloProjects/kilonova/web/ui/proposer"
	"github.com/KiloProjects/kilonova/web/ui/resources"
	"github.com/KiloProjects/kilonova/web/ui/static"
	"github.com/gorilla/schema"
)

// legalOverride renders <data dir>/legal/<name>.md, the instance's own version of a
// legal page, if the file exists. Kilonova's texts name kilonova.ro as the operator,
// so another instance replaces them with its own.
func (rt *Web) legalOverride(ctx context.Context, name string) (string, bool) {
	src, err := os.ReadFile(filepath.Join(config.Common.DataDir, "legal", name+".md"))
	if err != nil {
		if !errors.Is(err, fs.ErrNotExist) {
			slog.WarnContext(ctx, "Could not read legal page override", slog.String("page", name), slog.Any("err", err))
		}
		return "", false
	}
	out, err := rt.base.RenderMarkdown(src, nil)
	if err != nil {
		slog.WarnContext(ctx, "Could not render legal page override", slog.String("page", name), slog.Any("err", err))
		return "", false
	}
	return string(out), true
}

func (rt *Web) privacyPolicy(w http.ResponseWriter, r *http.Request) {
	content := static.PrivacyPolicy(r.Context(), rt.base.HostURL().JoinPath("").String())
	if html, ok := rt.legalOverride(r.Context(), "privacy"); ok {
		content = static.Custom(r.Context(), html)
	}
	rt.runLayout(w, r, &LayoutParams{
		Title:   kilonova.GetText(util.Language(r), "privacyPolicy"),
		Content: content,
	})
}

func (rt *Web) termsOfService(w http.ResponseWriter, r *http.Request) {
	content := static.TermsOfService(r.Context())
	if html, ok := rt.legalOverride(r.Context(), "terms"); ok {
		content = static.Custom(r.Context(), html)
	}
	rt.runLayout(w, r, &LayoutParams{
		Title:   kilonova.GetText(util.Language(r), "termsOfService"),
		Content: content,
	})
}

func (rt *Web) proposerPanel(w http.ResponseWriter, r *http.Request) {
	rt.runLayout(w, r, &LayoutParams{
		Title:   kilonova.GetText(util.Language(r), "panel.proposer"),
		Content: proposer.Panel(r.Context()),
	})
}

func (rt *Web) donationPage() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		donations, err := rt.base.Donations(r.Context())
		if err != nil {
			slog.WarnContext(r.Context(), "Couldn't get donations", slog.Any("err", err))
			donations = []*kilonova.Donation{}
		}

		rt.runLayout(w, r, &LayoutParams{
			Title: kilonova.GetText(util.Language(r), "donations"),
			Content: static.Donate(r.Context(), static.DonateParams{
				Donations:         donations,
				Status:            r.FormValue("status"),
				StripeButtonID:    flags.StripeButtonID.Get(r.Context()),
				StripePK:          flags.StripePK.Get(r.Context()),
				StripePaymentLink: flags.StripePaymentLink.Get(r.Context()),
				PaypalID:          flags.PaypalID.Get(r.Context()),
				BMACName:          flags.BuyMeACoffeeName.Get(r.Context()),
			}),
		})
	}
}

func (rt *Web) externalResources() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		// The listing is still a TODO page, so nothing is loaded yet.
		rt.runLayout(w, r, &LayoutParams{
			Title:   kilonova.GetText(util.Language(r), "external_resources"),
			Content: resources.TODO(r.Context()),
		})
	}
}

//nolint:unused
func (rt *Web) externalResource() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		rt.runLayout(w, r, &LayoutParams{
			Title:   util.ExternalResource(r).Name + " | " + flags.NavbarBranding.Get(r.Context()),
			Content: resources.TODO(r.Context()),
		})
	}
}

func (rt *Web) createExternalResourceView() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		rt.runLayout(w, r, &LayoutParams{
			Title:   kilonova.GetText(util.Language(r), "header.external_resources.new"),
			Content: resources.NewForm(r.Context(), util.Problem(r).ID),
		})
	}
}

func (rt *Web) createExternalResource() http.HandlerFunc {
	decoder := schema.NewDecoder()
	decoder.IgnoreUnknownKeys(true)
	decoder.SetAliasTag("json")
	return func(w http.ResponseWriter, r *http.Request) {
		var params struct {
			Name        string                `json:"name"`
			Description string                `json:"description"`
			URL         string                `json:"url"`
			Type        kilonova.ResourceType `json:"type"`
			PreApproved bool                  `json:"preApproved"`
		}
		r.ParseForm()
		if err := decoder.Decode(&params, r.Form); err != nil {
			htmxErrorToast(w, r, "Invalid request body")
			rt.statusPage(w, r, 400, "Invalid request body")
			return
		}
		if params.Name == "" || params.URL == "" || params.Type == "" {
			htmxErrorToast(w, r, "Invalid request body")
			rt.statusPage(w, r, 400, "Invalid request body")
			return
		}
		if params.PreApproved {
			params.PreApproved = user.UserBrief(r).IsAdmin()
		}

		res, err := rt.base.CreateExternalResource(
			r.Context(),
			params.Name, params.Description,
			params.URL,
			params.Type,
			user.UserBrief(r),
			util.Problem(r),
			params.PreApproved,
		)
		if err != nil {
			slog.WarnContext(r.Context(), "Couldn't create external resource", slog.Any("err", err))
			htmxErrorToast(w, r, "Couldn't create external resource")
			rt.statusPage(w, r, 500, "Couldn't create external resource")
			return
		}
		w.Header().Add("X-Resource-ID", fmt.Sprintf("%d", res.ID))
		htmxSuccessToast(w, r, "External resource created")
		w.Header().Add("HX-Redirect", fmt.Sprintf("/problems/%d", util.Problem(r).ID))
		http.Redirect(w, r, fmt.Sprintf("/problems/%d", util.Problem(r).ID), http.StatusOK)
	}
}
