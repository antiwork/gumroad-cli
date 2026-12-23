package pages

import (
	"errors"
	"net/http"
	"net/url"
	"strconv"

	"github.com/antiwork/gumroad-cli/internal/cmdutil"
	"github.com/antiwork/gumroad-cli/internal/output"
	"github.com/antiwork/gumroad-cli/internal/pageutil"
	"github.com/spf13/cobra"
)

type seoFields struct {
	SeoTitle                     *string `json:"seo_title"`
	SeoDescription               *string `json:"seo_description"`
	ArticleStructuredDataEnabled *bool   `json:"article_structured_data_enabled"`
}

type seoPageResponse struct {
	Page seoFields `json:"page"`
}

type seoUserResponse struct {
	User seoFields `json:"user"`
}

func newSeoCmd() *cobra.Command {
	var title string
	var description string
	var article bool

	cmd := &cobra.Command{
		Use:   "seo <slug>",
		Short: "Show or set a page's search fields and Article metadata",
		Long:  "Show or set the title and description that search engines and shared links show for a storefront page. For slugged pages, --article adds Article structured data to the canonical page; use --article=false to remove it. Without flags, print the current values. Pass an empty title or description to go back to the default.\n\nUse the slug \"profile\" for your store's home page; Article metadata is only available for slugged pages.",
		Args:  cmdutil.ExactArgs(1),
		Example: `  gumroad pages seo about
  gumroad pages seo about --title "About Jane's studio" --description "Hand-lettered posters and prints."
  gumroad pages seo profile --title "Hand-lettered posters"
  gumroad pages seo about --description ""
  gumroad pages seo guide --article
  gumroad pages seo guide --article=false`,
		RunE: func(c *cobra.Command, args []string) error {
			opts := cmdutil.OptionsFrom(c)
			slug := args[0]
			if slug == profileSlug && c.Flags().Changed("article") {
				return cmdutil.InvalidInputErrorf("--article is only available for slugged pages")
			}

			params := url.Values{}
			if c.Flags().Changed("title") {
				params.Set("seo_title", title)
			}
			if c.Flags().Changed("description") {
				params.Set("seo_description", description)
			}
			if c.Flags().Changed("article") {
				params.Set("article_structured_data_enabled", strconv.FormatBool(article))
			}

			// The home page's fields live on the seller profile, so they go
			// through the user endpoint, the same as `user update`.
			if slug == profileSlug {
				method, message := http.MethodGet, "Fetching search fields..."
				if len(params) > 0 {
					method, message = http.MethodPut, "Saving search fields..."
				}
				return cmdutil.RunRequestDecoded[seoUserResponse](opts, message, method, "/user", params, func(resp seoUserResponse) error {
					return renderSeo(opts, slug, resp.User, method == http.MethodPut)
				})
			}

			if len(params) == 0 {
				return cmdutil.RunRequestDecoded[seoPageResponse](opts, "Fetching search fields...", http.MethodGet, pagePath(slug), url.Values{"source_only": {"true"}}, func(resp seoPageResponse) error {
					return renderSeo(opts, slug, resp.Page, false)
				})
			}
			if opts.DryRun {
				return cmdutil.PrintDryRunRequest(opts, http.MethodPut, pagePath(slug), params)
			}
			data, err := cmdutil.RunRequestData(opts, "Saving search fields...", http.MethodPut, pagePath(slug), params)
			if err != nil {
				return pageutil.TranslateMissingScopeError(err)
			}
			resp, err := cmdutil.DecodeJSON[seoPageResponse](data)
			if err != nil {
				return err
			}
			// Older servers omit this field; SEO-only edits remain usable until the API ships.
			if c.Flags().Changed("article") && resp.Page.ArticleStructuredDataEnabled == nil {
				if params.Has("seo_title") || params.Has("seo_description") {
					return errors.New("Gumroad saved the search fields, but this API does not support Article structured data yet")
				}
				return errors.New("this Gumroad API does not support Article structured data yet")
			}
			if opts.UsesJSONOutput() {
				return cmdutil.PrintJSONResponse(opts, data)
			}
			err = renderSeo(opts, slug, resp.Page, true)
			return pageutil.TranslateMissingScopeError(err)
		},
	}

	cmd.Flags().StringVar(&title, "title", "", "Search title (empty to use the default)")
	cmd.Flags().StringVar(&description, "description", "", "Search description (empty to use the default)")
	cmd.Flags().BoolVar(&article, "article", false, "Emit Article structured data on this page (use --article=false to disable)")

	return cmd
}

func renderSeo(opts cmdutil.Options, slug string, fields seoFields, saved bool) error {
	title, description := valueOrEmpty(fields.SeoTitle), valueOrEmpty(fields.SeoDescription)
	if opts.PlainOutput {
		return output.PrintPlain(opts.Out(), [][]string{{slug, title, description}})
	}
	if opts.Quiet && saved {
		return nil
	}

	if err := output.Writef(opts.Out(), "Search title: %s\n", orDefault(title)); err != nil {
		return err
	}
	if err := output.Writef(opts.Out(), "Search description: %s\n", orDefault(description)); err != nil {
		return err
	}
	if slug == profileSlug || fields.ArticleStructuredDataEnabled == nil {
		return nil
	}
	status := "off"
	if *fields.ArticleStructuredDataEnabled {
		status = "on"
	}
	return output.Writef(opts.Out(), "Article structured data: %s\n", status)
}

func valueOrEmpty(value *string) string {
	if value == nil {
		return ""
	}
	return *value
}

func orDefault(value string) string {
	if value == "" {
		return "(default)"
	}
	return value
}
