package main

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"
)

const savedLogDays = 30

type execution struct {
	Name       string
	Properties struct {
		Status    string
		StartTime time.Time
	}
}

func listExecutions(ctx context.Context, az string, o options) ([]choice, error) {
	type currentResult struct {
		runs []execution
		err  error
	}
	current := make(chan currentResult, 1)
	go func() {
		runs, err := azureList[execution](ctx, az, "containerapp", "job", "execution", "list",
			"--name="+o.app, "--resource-group="+o.group, "--subscription="+o.subscription)
		if err != nil {
			err = fmt.Errorf("list current job executions: %w", err)
		}
		current <- currentResult{runs: runs, err: err}
	}()

	saved, savedErr := listSavedExecutions(ctx, az, o)
	result := <-current
	seen := make(map[string]bool, len(result.runs))
	runs := result.runs
	for _, run := range runs {
		seen[run.Name] = true
	}
	for _, run := range saved {
		if !seen[run.Name] {
			runs = append(runs, run)
			seen[run.Name] = true
		}
	}
	sort.SliceStable(runs, func(i, j int) bool {
		return runs[i].Properties.StartTime.After(runs[j].Properties.StartTime)
	})
	var rows []choice
	for _, run := range runs {
		if run.Name == "" {
			continue
		}
		detail := run.Properties.Status
		if !run.Properties.StartTime.IsZero() {
			detail = strings.TrimSpace(run.Properties.StartTime.UTC().Format("2006-01-02 15:04 UTC") + " " + detail)
		}
		rows = append(rows, choice{name: run.Name, detail: detail, id: run.Name})
	}
	return rows, errors.Join(result.err, savedErr)
}

func listSavedExecutions(ctx context.Context, az string, o options) ([]execution, error) {
	workspace, err := resolveWorkspace(ctx, az, o)
	if err != nil {
		return nil, fmt.Errorf("list saved executions: %w", err)
	}
	rows, err := queryWorkspace[struct {
		Name     string
		FirstLog time.Time
	}](ctx, az, o, workspace, savedExecutionsQuery(o, workspace))
	if err != nil {
		return nil, fmt.Errorf("list saved executions: %w", err)
	}
	runs := make([]execution, 0, len(rows))
	for _, row := range rows {
		run := execution{Name: row.Name}
		run.Properties.StartTime = row.FirstLog
		run.Properties.Status = "Saved logs"
		runs = append(runs, run)
	}
	return runs, nil
}

func streamHistory(ctx context.Context, az string, o options, events chan<- streamEvent) error {
	workspace, err := resolveWorkspace(ctx, az, o)
	if err != nil {
		return err
	}
	rows, err := queryWorkspace[struct {
		TimeGenerated time.Time
		ContainerName string
		Replica       string
		Log           string
	}](ctx, az, o, workspace, historyQuery(o, workspace))
	if err != nil {
		return fmt.Errorf("read saved logs from Log Analytics: %w", err)
	}
	replicaPrefix := o.historyExecution + "-"
	for _, row := range rows {
		e := parseLog(row.Log)
		if !row.TimeGenerated.IsZero() {
			e.timestamp = row.TimeGenerated.UTC().Format("15:04:05")
		}
		if row.ContainerName != "" {
			e.source = "[" + terminalText(row.ContainerName) + "] "
		}
		// Some rows identify only the execution, not a specific replica.
		if suffix, ok := strings.CutPrefix(row.Replica, replicaPrefix); ok && suffix != "" {
			e.source += "[replica " + terminalText(suffix) + "] "
		}
		if !sendEvent(ctx, events, streamEvent{entry: e}) {
			break
		}
	}
	return nil
}

func queryWorkspace[T any](ctx context.Context, az string, o options, workspace jobWorkspace, query string) ([]T, error) {
	return azureList[T](ctx, az, "monitor", "log-analytics", "query", "--workspace="+workspace.ID,
		"--subscription="+o.subscription, "--analytics-query="+query)
}

// workspaceMaxAge bounds how long a job's workspace is trusted from the cache;
// environments rarely move to another workspace.
const workspaceMaxAge = 7 * 24 * time.Hour

type jobWorkspace struct {
	ID            string
	EnvironmentID string
	LogEnvName    string // EnvironmentName_s can be the first label of the default domain.
}

// resolveWorkspace finds the Log Analytics workspace that stores a job's logs.
// It takes two Azure CLI calls, so the answer is cached on disk.
func resolveWorkspace(ctx context.Context, az string, o options) (jobWorkspace, error) {
	key := "job-workspace-v2|" + o.subscription + "|" + o.group + "|" + o.app
	if workspace, ok := cacheGet[jobWorkspace](o.cache, key, workspaceMaxAge); ok && workspace.ID != "" {
		return workspace, nil
	}
	environment, err := azureJSON[string](ctx, az, "containerapp", "job", "show", "--name="+o.app,
		"--resource-group="+o.group, "--subscription="+o.subscription, "--query", "properties.environmentId")
	if err != nil {
		return jobWorkspace{}, fmt.Errorf("find job environment: %w", err)
	}
	if environment == "" {
		return jobWorkspace{}, errors.New("could not find the job's Container Apps environment")
	}
	config, err := azureJSON[struct {
		Workspace     string
		DefaultDomain string
	}](ctx, az, "containerapp", "env", "show", "--ids="+environment,
		"--query", "{workspace:properties.appLogsConfiguration.logAnalyticsConfiguration.customerId,defaultDomain:properties.defaultDomain}")
	if err != nil {
		return jobWorkspace{}, fmt.Errorf("find Log Analytics workspace: %w", err)
	}
	if config.Workspace == "" {
		return jobWorkspace{}, errors.New("no workspace found in the environment's Log Analytics configuration; Azure Monitor diagnostic destinations are not supported here yet")
	}
	logEnvName, _, _ := strings.Cut(config.DefaultDomain, ".")
	workspace := jobWorkspace{ID: config.Workspace, EnvironmentID: environment, LogEnvName: logEnvName}
	cachePut(o.cache, key, workspace)
	return workspace, nil
}

func jobConsoleLogs(o options, workspace jobWorkspace) string {
	jobID := fmt.Sprintf("/subscriptions/%s/resourceGroups/%s/providers/Microsoft.App/jobs/%s", o.subscription, o.group, o.app)
	environment := workspace.EnvironmentID[strings.LastIndex(workspace.EnvironmentID, "/")+1:]
	return fmt.Sprintf(`ContainerAppConsoleLogs_CL
| where TimeGenerated > ago(%[6]dd)
| extend JobName=tostring(column_ifexists("ContainerJobName_s", "")), ResourceId=tostring(column_ifexists("_ResourceId", "")), LogEnvironment=tostring(column_ifexists("EnvironmentName_s", ""))
| where JobName =~ %[1]q or (isempty(JobName) and ResourceId =~ %[2]q)
| where ResourceId in~ (%[2]q, %[3]q) or (isempty(ResourceId) and isnotempty(LogEnvironment) and LogEnvironment in~ (%[4]q, %[5]q))
| extend Replica=tostring(column_ifexists("ContainerGroupName_s", ""))`, o.app, jobID, workspace.EnvironmentID, environment, workspace.LogEnvName, savedLogDays)
}

func savedExecutionsQuery(o options, workspace jobWorkspace) string {
	// The replica name is the execution name followed by a replica suffix.
	// Some records store just the execution name in the same column.
	return jobConsoleLogs(o, workspace) + fmt.Sprintf(`
| where Replica startswith_cs %[1]q
| extend RunSuffix=extract(@"^([^-]+)(?:-[^-]+)?$", 1, substring(Replica, strlen(%[1]q)))
| where isnotempty(RunSuffix)
| summarize FirstLog=min(TimeGenerated) by Name=strcat(%[1]q, RunSuffix)`, o.app+"-")
}

func historyQuery(o options, workspace jobWorkspace) string {
	return jobConsoleLogs(o, workspace) + fmt.Sprintf(`
| where Replica == %[1]q or Replica startswith_cs %[2]q
| project TimeGenerated, ContainerName=tostring(column_ifexists("ContainerName_s", "")), Replica, Log=Log_s
| top %[3]d by TimeGenerated desc
| order by TimeGenerated asc`, o.historyExecution, o.historyExecution+"-", historyLines)
}
