package pages

import (
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/antiwork/gumroad-cli/internal/testutil"
	"github.com/spf13/cobra"
)

func seoPageJSON(seoTitle, seoDescription any) map[string]any {
	page := pageJSON("about", "About", nil)
	page["seo_title"] = seoTitle
	page["seo_description"] = seoDescription
	return page
}

func TestSeo_ShowsPageFieldsWithDefaults(t *testing.T) {
	var gotMethod, gotPath, gotSourceOnly string
	testutil.Setup(t, func(w http.ResponseWriter, r *http.Request) {
		gotMethod = r.Method
		gotPath = r.URL.Path
		gotSourceOnly = r.URL.Query().Get("source_only")
		testutil.JSON(t, w, map[string]any{"success": true, "page": seoPageJSON("About Jane", nil)})
	})

	cmd := testutil.Command(newSeoCmd(), testutil.Quiet(false), testutil.NoColor(true))
	cmd.SetArgs([]string{"about"})
	out := testutil.CaptureStdout(func() { testutil.MustExecute(t, cmd) })

	if gotMethod != http.MethodGet || gotPath != "/pages/about" || gotSourceOnly != "true" {
		t.Errorf("got %s %s source_only=%q, want GET /pages/about source_only=true", gotMethod, gotPath, gotSourceOnly)
	}
	if !strings.Contains(out, "Search title: About Jane") || !strings.Contains(out, "Search description: (default)") {
		t.Errorf("output missing search fields: %q", out)
	}
}

func TestSeo_SendsOnlyTheFlagsGiven(t *testing.T) {
	var gotMethod, gotPath string
	var gotForm url.Values
	testutil.Setup(t, func(w http.ResponseWriter, r *http.Request) {
		gotMethod = r.Method
		gotPath = r.URL.Path
		_ = r.ParseForm()
		gotForm = r.PostForm
		testutil.JSON(t, w, map[string]any{"success": true, "page": seoPageJSON(nil, "Who I am.")})
	})

	cmd := testutil.Command(newSeoCmd(), testutil.Quiet(false), testutil.NoColor(true))
	cmd.SetArgs([]string{"about", "--title", "", "--description", "Who I am."})
	out := testutil.CaptureStdout(func() { testutil.MustExecute(t, cmd) })

	if gotMethod != http.MethodPut || gotPath != "/pages/about" {
		t.Errorf("got %s %s, want PUT /pages/about", gotMethod, gotPath)
	}
	if title, ok := gotForm["seo_title"]; !ok || title[0] != "" {
		t.Errorf("want an empty seo_title to clear the field, got %v", gotForm)
	}
	if gotForm.Get("seo_description") != "Who I am." {
		t.Errorf("got seo_description=%q", gotForm.Get("seo_description"))
	}
	if !strings.Contains(out, "Search title: (default)") {
		t.Errorf("output missing cleared title: %q", out)
	}
}

func TestSeo_LeavesAnOmittedFlagOut(t *testing.T) {
	var gotForm url.Values
	testutil.Setup(t, func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		gotForm = r.PostForm
		testutil.JSON(t, w, map[string]any{"success": true, "page": seoPageJSON("About Jane", nil)})
	})

	cmd := testutil.Command(newSeoCmd(), testutil.Quiet(false), testutil.NoColor(true))
	cmd.SetArgs([]string{"about", "--title", "About Jane"})
	testutil.CaptureStdout(func() { testutil.MustExecute(t, cmd) })

	if _, ok := gotForm["seo_description"]; ok {
		t.Errorf("an omitted flag must not be sent, got %v", gotForm)
	}
}

func TestSeo_TogglesArticleStructuredData(t *testing.T) {
	for _, tc := range []struct {
		name   string
		flag   string
		want   string
		status string
	}{
		{"enable", "--article", "true", "on"},
		{"disable", "--article=false", "false", "off"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var gotForm url.Values
			testutil.Setup(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodPut || r.URL.Path != "/pages/guide" {
					t.Errorf("got %s %s, want PUT /pages/guide", r.Method, r.URL.Path)
				}
				_ = r.ParseForm()
				gotForm = r.PostForm
				page := seoPageJSON("Guide", nil)
				page["article_structured_data_enabled"] = tc.want == "true"
				testutil.JSON(t, w, map[string]any{"success": true, "page": page})
			})

			cmd := testutil.Command(newSeoCmd(), testutil.Quiet(false), testutil.NoColor(true))
			cmd.SetArgs([]string{"guide", tc.flag})
			out := testutil.CaptureStdout(func() { testutil.MustExecute(t, cmd) })

			if gotForm.Get("article_structured_data_enabled") != tc.want {
				t.Errorf("got Article setting %q, want %q", gotForm.Get("article_structured_data_enabled"), tc.want)
			}
			if _, ok := gotForm["seo_title"]; ok {
				t.Errorf("Article toggle sent an unrelated title: %v", gotForm)
			}
			if !strings.Contains(out, "Article structured data: "+tc.status) {
				t.Errorf("output missing Article status: %q", out)
			}
		})
	}
}

func TestSeo_RejectsArticleSettingOnProfile(t *testing.T) {
	requests := 0
	testutil.Setup(t, func(w http.ResponseWriter, r *http.Request) { requests++ })

	cmd := testutil.Command(newSeoCmd())
	cmd.SetArgs([]string{"profile", "--article"})
	err := cmd.Execute()
	if err == nil || !strings.Contains(err.Error(), "only available for slugged pages") {
		t.Fatalf("expected a profile restriction, got %v", err)
	}
	if requests != 0 {
		t.Errorf("profile setting made %d requests", requests)
	}
}

func TestSeo_RejectsArticleSaveWhenServerDoesNotReturnTheFlag(t *testing.T) {
	for _, tc := range []struct {
		name string
		json bool
	}{
		{"human", false},
		{"json", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			testutil.Setup(t, func(w http.ResponseWriter, r *http.Request) {
				testutil.JSON(t, w, map[string]any{"success": true, "page": seoPageJSON("Guide", nil)})
			})

			var cmd *cobra.Command
			if tc.json {
				cmd = testutil.Command(newSeoCmd(), testutil.JSONOutput())
			} else {
				cmd = testutil.Command(newSeoCmd())
			}
			cmd.SetArgs([]string{"guide", "--article"})
			err := cmd.Execute()
			if err == nil || !strings.Contains(err.Error(), "does not support Article structured data yet") {
				t.Fatalf("expected an unsupported API error, got %v", err)
			}
		})
	}
}

func TestSeo_ReportsPartialSaveOnOlderServers(t *testing.T) {
	for _, flag := range []string{"--title", "--description"} {
		t.Run(flag, func(t *testing.T) {
			testutil.Setup(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodPut || r.FormValue("article_structured_data_enabled") != "false" || r.FormValue("seo_"+strings.TrimPrefix(flag, "--")) != "Updated" {
					t.Errorf("unexpected edit: %s %v", r.Method, r.Form)
				}
				page := seoPageJSON("Guide", nil)
				page["seo_"+strings.TrimPrefix(flag, "--")] = "Updated"
				testutil.JSON(t, w, map[string]any{"success": true, "page": page})
			})
			cmd := testutil.Command(newSeoCmd())
			cmd.SetArgs([]string{"guide", flag, "Updated", "--article=false"})
			err := cmd.Execute()
			if err == nil || !strings.Contains(err.Error(), "saved the search fields") || !strings.Contains(err.Error(), "does not support Article") {
				t.Fatalf("expected a partial save error, got %v", err)
			}
		})
	}
}

func TestSeo_ReadsArticleStatus(t *testing.T) {
	testutil.Setup(t, func(w http.ResponseWriter, r *http.Request) {
		page := seoPageJSON("Guide", nil)
		page["article_structured_data_enabled"] = true
		testutil.JSON(t, w, map[string]any{"success": true, "page": page})
	})

	cmd := testutil.Command(newSeoCmd(), testutil.Quiet(false))
	cmd.SetArgs([]string{"guide"})
	out := testutil.CaptureStdout(func() { testutil.MustExecute(t, cmd) })
	if !strings.Contains(out, "Article structured data: on") {
		t.Errorf("output missing Article status: %q", out)
	}
}

func TestSeo_ProfileGoesThroughUserEndpoint(t *testing.T) {
	var gotMethod, gotPath string
	var gotForm url.Values
	testutil.Setup(t, func(w http.ResponseWriter, r *http.Request) {
		gotMethod = r.Method
		gotPath = r.URL.Path
		_ = r.ParseForm()
		gotForm = r.PostForm
		testutil.JSON(t, w, map[string]any{"success": true, "user": map[string]any{"name": "Jane", "seo_title": "Hand-lettered posters", "seo_description": nil}})
	})

	cmd := testutil.Command(newSeoCmd(), testutil.Quiet(false), testutil.NoColor(true))
	cmd.SetArgs([]string{"profile", "--title", "Hand-lettered posters"})
	out := testutil.CaptureStdout(func() { testutil.MustExecute(t, cmd) })

	if gotMethod != http.MethodPut || gotPath != "/user" {
		t.Errorf("got %s %s, want PUT /user", gotMethod, gotPath)
	}
	if gotForm.Get("seo_title") != "Hand-lettered posters" {
		t.Errorf("got seo_title=%q", gotForm.Get("seo_title"))
	}
	if !strings.Contains(out, "Search title: Hand-lettered posters") {
		t.Errorf("output missing search title: %q", out)
	}
}

func TestSeo_ShowsProfileFields(t *testing.T) {
	var gotMethod, gotPath string
	testutil.Setup(t, func(w http.ResponseWriter, r *http.Request) {
		gotMethod = r.Method
		gotPath = r.URL.Path
		testutil.JSON(t, w, map[string]any{"success": true, "user": map[string]any{"seo_title": nil, "seo_description": "Posters and prints."}})
	})

	cmd := testutil.Command(newSeoCmd(), testutil.Quiet(false), testutil.NoColor(true))
	cmd.SetArgs([]string{"profile"})
	out := testutil.CaptureStdout(func() { testutil.MustExecute(t, cmd) })

	if gotMethod != http.MethodGet || gotPath != "/user" {
		t.Errorf("got %s %s, want GET /user", gotMethod, gotPath)
	}
	if !strings.Contains(out, "Search description: Posters and prints.") {
		t.Errorf("output missing search description: %q", out)
	}
}

func TestSeo_QuietStillPrintsARead(t *testing.T) {
	testutil.Setup(t, func(w http.ResponseWriter, r *http.Request) {
		testutil.JSON(t, w, map[string]any{"success": true, "page": seoPageJSON("About Jane", nil)})
	})

	cmd := testutil.Command(newSeoCmd(), testutil.Quiet(true), testutil.NoColor(true))
	cmd.SetArgs([]string{"about"})
	out := testutil.CaptureStdout(func() { testutil.MustExecute(t, cmd) })

	if !strings.Contains(out, "Search title: About Jane") {
		t.Errorf("a quiet read must still print the fields, got %q", out)
	}
}

func TestSeo_QuietSilencesASave(t *testing.T) {
	testutil.Setup(t, func(w http.ResponseWriter, r *http.Request) {
		testutil.JSON(t, w, map[string]any{"success": true, "page": seoPageJSON("About Jane", nil)})
	})

	cmd := testutil.Command(newSeoCmd(), testutil.Quiet(true), testutil.NoColor(true))
	cmd.SetArgs([]string{"about", "--title", "About Jane"})
	out := testutil.CaptureStdout(func() { testutil.MustExecute(t, cmd) })

	if out != "" {
		t.Errorf("a quiet save must print nothing, got %q", out)
	}
}

func TestSeo_MissingScopeGetsReauthHint(t *testing.T) {
	testutil.Setup(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusForbidden)
		testutil.RawJSON(t, w, `{"success": false, "message": "This endpoint requires the edit_profile scope."}`)
	})

	cmd := testutil.Command(newSeoCmd(), testutil.Quiet(false), testutil.NoColor(true))
	cmd.SetArgs([]string{"about", "--title", "About Jane"})
	err := cmd.Execute()
	hinted, ok := err.(interface{ GetHint() string })
	if !ok || !strings.Contains(hinted.GetHint(), "gumroad auth login") {
		t.Fatalf("expected re-auth hint, got: %v", err)
	}
}

func TestSeo_PlainOutputPrintsSlugTitleAndDescription(t *testing.T) {
	testutil.Setup(t, func(w http.ResponseWriter, r *http.Request) {
		page := seoPageJSON("About Jane", nil)
		page["article_structured_data_enabled"] = true
		testutil.JSON(t, w, map[string]any{"success": true, "page": page})
	})

	cmd := testutil.Command(newSeoCmd(), testutil.PlainOutput())
	cmd.SetArgs([]string{"about"})
	out := testutil.CaptureStdout(func() { testutil.MustExecute(t, cmd) })

	if out != "about\tAbout Jane\t\n" {
		t.Errorf("got %q, want slug, title and an empty description column", out)
	}
}

func TestSeo_PlainOutputForProfilePrintsBothFields(t *testing.T) {
	testutil.Setup(t, func(w http.ResponseWriter, r *http.Request) {
		testutil.JSON(t, w, map[string]any{"success": true, "user": map[string]any{"seo_title": "Hand-lettered posters", "seo_description": "Posters and prints."}})
	})

	cmd := testutil.Command(newSeoCmd(), testutil.PlainOutput())
	cmd.SetArgs([]string{"profile"})
	out := testutil.CaptureStdout(func() { testutil.MustExecute(t, cmd) })

	if out != "profile\tHand-lettered posters\tPosters and prints.\n" {
		t.Errorf("got %q, want slug, title and description columns in that order", out)
	}
}
