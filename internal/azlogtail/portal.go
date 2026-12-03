package azlogtail

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"os/exec"
	"regexp"
	"runtime"

	tea "github.com/charmbracelet/bubbletea"
)

// portalTarget names the Azure resource a view shows. The portal has no
// documented link to a single job execution, so an execution opens its job.
type portalTarget struct {
	subscription, group, name string
	job                       bool
	appService                bool
}

var subscriptionGUID = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)

func (t portalTarget) url() string {
	path := "/subscriptions/" + url.PathEscape(t.subscription)
	if t.group != "" && t.name != "" {
		provider := "Microsoft.App/containerApps"
		switch {
		case t.job:
			provider = "Microsoft.App/jobs"
		case t.appService:
			provider = "Microsoft.Web/sites"
		}
		path += "/resourceGroups/" + url.PathEscape(t.group) + "/providers/" + provider + "/" + url.PathEscape(t.name)
	}
	return "https://portal.azure.com/#@/resource" + path + "/overview"
}

// openPortal opens the target in the browser. A subscription given by name, or
// not given at all, is looked up first because portal links need its ID.
func openPortal(ctx context.Context, az string, t portalTarget) tea.Cmd {
	return func() tea.Msg {
		if az == demoAzure {
			return noticeMsg{text: "Azure portal links are not available in demo mode", err: true}
		}
		if !subscriptionGUID.MatchString(t.subscription) {
			id, err := subscriptionID(ctx, az, t.subscription)
			if err != nil {
				return noticeMsg{text: "find subscription: " + err.Error(), err: true}
			}
			t.subscription = id
		}
		link := t.url()
		if err := openBrowser(link); err != nil {
			if copyText(link) == nil {
				return noticeMsg{text: "Could not open a browser; copied the Azure portal link"}
			}
			return noticeMsg{text: "open Azure portal: " + err.Error(), err: true}
		}
		return noticeMsg{text: "Opened the Azure portal"}
	}
}

func subscriptionID(ctx context.Context, az, subscription string) (string, error) {
	args := []string{"account", "show", "--query", "id"}
	if subscription != "" {
		args = append(args, "--subscription="+subscription)
	}
	id, err := azureJSON[string](ctx, az, args...)
	if err == nil && id == "" {
		err = errors.New("the Azure CLI returned no subscription ID")
	}
	return id, err
}

var openBrowser = func(link string) error {
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "darwin":
		cmd = exec.Command("open", link)
	case "windows":
		cmd = exec.Command("rundll32", "url.dll,FileProtocolHandler", link)
	default:
		cmd = exec.Command("xdg-open", link)
	}
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("start %s: %w", cmd.Path, err)
	}
	go cmd.Wait()
	return nil
}
