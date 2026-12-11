package offercodes

import (
	"encoding/json"
	"fmt"
	"io"
	"net/url"

	"github.com/antiwork/gumroad-cli/internal/api"
	"github.com/antiwork/gumroad-cli/internal/cmdutil"
	"github.com/antiwork/gumroad-cli/internal/config"
	"github.com/antiwork/gumroad-cli/internal/output"
	"github.com/spf13/cobra"
)

type offerCodeListItem struct {
	ID               string      `json:"id"`
	Name             string      `json:"name"`
	AmountOff        api.JSONInt `json:"amount_off"`
	PercentOff       api.JSONInt `json:"percent_off"`
	MaxPurchaseCount api.JSONInt `json:"max_purchase_count"`
	Universal        bool        `json:"universal"`
}

type offerCodeListResponse struct {
	OfferCodes    []offerCodeListItem
	RawOfferCodes []json.RawMessage
	NextPageKey   string
}

func (resp *offerCodeListResponse) UnmarshalJSON(data []byte) error {
	var raw struct {
		OfferCodes  []json.RawMessage `json:"offer_codes"`
		NextPageKey string            `json:"next_page_key,omitempty"`
	}
	if err := json.Unmarshal(data, &raw); err != nil {
		return err
	}

	items := make([]offerCodeListItem, 0, len(raw.OfferCodes))
	for _, data := range raw.OfferCodes {
		var item offerCodeListItem
		if err := json.Unmarshal(data, &item); err != nil {
			return err
		}
		items = append(items, item)
	}

	resp.OfferCodes = items
	resp.RawOfferCodes = raw.OfferCodes
	resp.NextPageKey = raw.NextPageKey
	return nil
}

func newListCmd() *cobra.Command {
	var product, pageKey string
	var all bool

	cmd := &cobra.Command{
		Use:   "list",
		Short: "List offer codes for a product",
		Long:  "List a product's own offer codes and the universal codes that apply to it, newest first.",
		Args:  cmdutil.ExactArgs(0),
		Example: `  gumroad offer-codes list --product <id>
  gumroad offer-codes list --product <id> --all`,
		RunE: func(c *cobra.Command, args []string) error {
			opts := cmdutil.OptionsFrom(c)
			if product == "" {
				return cmdutil.MissingFlagError(c, "--product")
			}

			params := url.Values{}
			if pageKey != "" {
				params.Set("page_key", pageKey)
			}
			if all {
				return streamOfferCodeListAll(opts, product, params)
			}

			return cmdutil.RunRequestDecoded[offerCodeListResponse](opts, "Fetching offer codes...", "GET", offerCodesPath(product), params, func(resp offerCodeListResponse) error {
				return renderOfferCodeList(opts, product, resp)
			})
		},
	}

	cmd.Flags().StringVar(&product, "product", "", "Product ID (required)")
	cmd.Flags().StringVar(&pageKey, "page-key", "", "Pagination cursor")
	cmd.Flags().BoolVar(&all, "all", false, "Fetch all pages")
	cmd.MarkFlagsMutuallyExclusive("all", "page-key")

	return cmd
}

func offerCodesPath(product string) string {
	return cmdutil.JoinPath("products", product, "offer_codes")
}

func renderOfferCodeList(opts cmdutil.Options, product string, resp offerCodeListResponse) error {
	if len(resp.OfferCodes) == 0 {
		return renderEmptyOfferCodeList(opts, product, resp.NextPageKey)
	}

	if opts.PlainOutput {
		return writeOfferCodesPlain(opts.Out(), resp.OfferCodes)
	}

	style := opts.Style()
	return output.WithPager(opts.Out(), opts.Err(), func(w io.Writer) error {
		if err := writeOfferCodesTable(w, style, resp.OfferCodes); err != nil {
			return err
		}
		if resp.NextPageKey != "" && !opts.Quiet {
			return output.Writeln(w, style.Dim("\nMore results available: "+offerCodePaginationHint(product, resp.NextPageKey)))
		}
		return nil
	})
}

func renderEmptyOfferCodeList(opts cmdutil.Options, product, nextPageKey string) error {
	if nextPageKey == "" || opts.PlainOutput || opts.Quiet {
		return cmdutil.PrintInfo(opts, "No offer codes found.")
	}

	style := opts.Style()
	return output.WithPager(opts.Out(), opts.Err(), func(w io.Writer) error {
		if err := output.Writeln(w, "No offer codes found on this page."); err != nil {
			return err
		}
		return output.Writeln(w, style.Dim("More results available: "+offerCodePaginationHint(product, nextPageKey)))
	})
}

func offerCodePaginationHint(product, nextPageKey string) string {
	return cmdutil.ReplayCommand("gumroad offer-codes list",
		cmdutil.CommandArg{Flag: "--product", Value: product},
		cmdutil.CommandArg{Flag: "--page-key", Value: nextPageKey},
	)
}

func streamOfferCodeListAll(opts cmdutil.Options, product string, params url.Values) error {
	token, err := config.Token()
	if err != nil {
		return err
	}

	sp := output.NewSpinnerTo("Fetching offer codes...", opts.Err())
	if cmdutil.ShouldShowSpinner(opts) {
		sp.Start()
	}
	defer sp.Stop()

	client := cmdutil.NewAPIClient(opts, token)
	style := opts.Style()
	walkPages := func(visit cmdutil.PageVisitor[offerCodeListResponse]) error {
		return cmdutil.WalkPagesWithDelay[offerCodeListResponse](opts.Context, opts.PageDelay, client, offerCodesPath(product), params, func(page offerCodeListResponse) string {
			return page.NextPageKey
		}, visit)
	}

	return cmdutil.StreamPaginatedPages(opts, cmdutil.PaginatedPageOutputConfig[offerCodeListResponse]{
		JSONKey:      "offer_codes",
		EmptyMessage: "No offer codes found.",
		Walk:         walkPages,
		HasItems: func(page offerCodeListResponse) bool {
			return len(page.OfferCodes) > 0
		},
		WriteItems: func(page offerCodeListResponse, writeItem func(any) error) error {
			for _, item := range page.RawOfferCodes {
				if err := writeItem(item); err != nil {
					return err
				}
			}
			return nil
		},
		WritePlainPage: func(w io.Writer, page offerCodeListResponse) error {
			return writeOfferCodesPlain(w, page.OfferCodes)
		},
		WriteTablePage: func(w io.Writer, page offerCodeListResponse) error {
			return writeOfferCodesTable(w, style, page.OfferCodes)
		},
	})
}

func writeOfferCodesPlain(w io.Writer, items []offerCodeListItem) error {
	var rows [][]string
	for _, oc := range items {
		rows = append(rows, []string{
			oc.ID,
			oc.Name,
			formatOfferCodeDiscount(oc.AmountOff, oc.PercentOff),
			formatOfferCodeMaxUses(oc.MaxPurchaseCount),
			formatOfferCodeUniversal(oc.Universal),
		})
	}
	return output.PrintPlain(w, rows)
}

func writeOfferCodesTable(w io.Writer, style output.Styler, items []offerCodeListItem) error {
	tbl := output.NewStyledTable(style, "ID", "NAME", "DISCOUNT", "MAX USES", "UNIVERSAL")
	for _, oc := range items {
		tbl.AddRow(
			oc.ID,
			oc.Name,
			formatOfferCodeDiscount(oc.AmountOff, oc.PercentOff),
			formatOfferCodeMaxUses(oc.MaxPurchaseCount),
			formatOfferCodeUniversal(oc.Universal),
		)
	}
	return tbl.Render(w)
}

func formatOfferCodeDiscount(amountOff, percentOff api.JSONInt) string {
	if amountOff > 0 {
		return fmt.Sprintf("%d cents off", amountOff)
	}
	return fmt.Sprintf("%d%%", percentOff)
}

func formatOfferCodeMaxUses(maxPurchaseCount api.JSONInt) string {
	if maxPurchaseCount > 0 {
		return fmt.Sprintf("%d", maxPurchaseCount)
	}
	return "unlimited"
}

func formatOfferCodeUniversal(universal bool) string {
	if universal {
		return "yes"
	}
	return "no"
}
