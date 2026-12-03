package azlogtail

import (
	"context"
	"encoding/json"
	"fmt"
	"hash/fnv"
	"math/rand/v2"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// demoAzure stands in for the Azure CLI path in demo mode. azureOutput and
// streamAzure answer its calls from generated data, so the rest of acatail
// takes the same code paths as it does against Azure.
const demoAzure = "acatail-demo-azure"

type demoSubscription struct {
	name, id string
	apps     []demoApp
	jobs     []demoJob
}

type demoApp struct {
	name, group string
	containers  []string
	profile     string
}

var demoWebApp = demoApp{"customer-portal", "shop-platform", []string{"web"}, "web"}

type demoJob struct {
	name, group string
	containers  []string
	every       time.Duration // time between executions
	runs        int           // executions whose console logs are still saved
	listed      int           // executions the execution list API still returns
	failEvery   int           // about one in failEvery executions fails; 0 never fails
	running     bool          // the latest execution is still running
	profile     string
}

var demoSubscriptions = func() []demoSubscription {
	apps := []demoApp{
		{"web-frontend", "shop-services", []string{"web"}, "web"},
		{"api-gateway", "shop-services", []string{"gateway"}, "web"},
		{"order-api", "shop-services", []string{"order-api"}, "api"},
		{"payment-api", "shop-services", []string{"payment-api"}, "api"},
		{"product-api", "shop-services", []string{"product-api"}, "api"},
		{"search-api", "shop-services", []string{"search-api"}, "api"},
		{"admin-dashboard", "shop-platform", []string{"admin"}, "web"},
		{"email-sender", "shop-platform", []string{"email-sender"}, "worker"},
	}
	h, d, m := time.Hour, 24*time.Hour, time.Minute
	jobs := []demoJob{
		{"daily-invoice", "shop-batch", []string{"invoice"}, d, 28, 10, 9, false, "billing"},
		{"invoice-csv-export", "shop-batch", []string{"exporter"}, 6 * h, 100, 12, 0, false, "export"},
		{"hourly-stock-sync", "shop-batch", []string{"stock-sync"}, h, 300, 20, 25, true, "sync"},
		{"payment-reconcile", "shop-batch", []string{"reconciler"}, 4 * h, 150, 15, 7, false, "reconcile"},
		{"nightly-search-reindex", "shop-batch", []string{"indexer"}, d, 25, 10, 0, false, "reindex"},
		{"daily-email-digest", "shop-batch", []string{"mailer"}, d, 25, 10, 13, false, "email"},
		{"image-resize-on-upload", "shop-batch", []string{"resizer"}, 20 * m, 400, 30, 40, true, "images"},
		{"warehouse-etl", "shop-data", []string{"etl", "metrics-sidecar"}, 3 * h, 200, 20, 11, true, "etl"},
		{"ml-features-daily", "shop-data", []string{"builder"}, d, 20, 8, 5, false, "ml"},
		{"db-vacuum-nightly", "shop-platform", []string{"maintenance"}, d, 20, 10, 0, false, "dbmaint"},
		{"expired-session-cleanup", "shop-platform", []string{"cleanup"}, 30 * m, 500, 40, 0, false, "cleanup"},
		{"tls-cert-renewal", "shop-platform", []string{"certbot"}, 7 * d, 4, 4, 0, false, "cert"},
	}
	// Staging has the same resource names, as is usual across subscriptions.
	staging := demoSubscription{name: "Demo Shop (Staging)", id: "3c9e1a70-52d4-4f8b-a6e2-7b1d09c4e835", apps: apps[:6]}
	for _, j := range jobs[:6] {
		j.runs, j.listed, j.running = min(j.runs, 10), min(j.listed, 5), false
		staging.jobs = append(staging.jobs, j)
	}
	return []demoSubscription{
		{name: "Demo Shop (Production)", id: "8f2b6c1e-4d3a-4b8e-9c71-2a5d0e3f6b10", apps: apps, jobs: jobs},
		staging,
	}
}()

// demoRun is one job execution.
type demoRun struct {
	name, replica, status string
	start                 time.Time
	slot                  int64
}

func demoHash(parts ...any) uint64 {
	h := fnv.New64a()
	fmt.Fprint(h, parts...)
	return h.Sum64()
}

func demoSuffix(seed uint64, n int) string {
	const letters = "abcdefghijklmnopqrstuvwxyz0123456789"
	b := make([]byte, n)
	for i := range b {
		b[i] = letters[seed%uint64(len(letters))]
		seed /= uint64(len(letters))
	}
	return string(b)
}

// executions returns the job's executions, newest first. Names come from the
// schedule slot, so they stay the same from one call to the next.
func (j demoJob) executions(now time.Time) []demoRun {
	every := int64(j.every / time.Second)
	latest := now.Unix() / every
	var runs []demoRun
	for i := range int64(j.runs) {
		slot := latest - i
		seed := demoHash(j.name, slot)
		start := time.Unix(slot*every, 0).UTC().Add(time.Duration(seed%uint64(min(every/10, 180))) * time.Second)
		if start.After(now) || now.Sub(start) > savedLogDays*24*time.Hour {
			continue
		}
		run := demoRun{name: j.name + "-" + demoSuffix(seed, 7), start: start, slot: slot, status: "Succeeded"}
		run.replica = run.name + "-" + demoSuffix(seed>>32, 5)
		switch {
		case i == 0 && j.running:
			run.status = "Running"
		case j.failEvery > 0 && seed%uint64(j.failEvery) == 0:
			run.status = "Failed"
		}
		runs = append(runs, run)
	}
	return runs
}

type demoRow struct {
	time      time.Time
	container string
	log       string
}

// logs returns an execution's console output. A running execution has only
// the lines written so far.
func (j demoJob) logs(run demoRun, now time.Time) []demoRow {
	g := newDemoGen(demoHash(run.name), run.start, j.containers)
	g.startJob(j)
	if run.status == "Running" {
		for i := 0; g.t.Before(now); i++ {
			g.jobStep(j, i)
		}
		return g.rows
	}
	steps := 6 + g.r.IntN(30)
	for i := range steps {
		g.jobStep(j, i)
	}
	g.finishJob(j, run.status == "Failed")
	return g.rows
}

func (s demoSubscription) job(name string) (demoJob, bool) {
	for _, j := range s.jobs {
		if j.name == name {
			return j, true
		}
	}
	return demoJob{}, false
}

func (s demoSubscription) app(name string) (demoApp, bool) {
	for _, a := range s.apps {
		if a.name == name {
			return a, true
		}
	}
	return demoApp{}, false
}

func demoArg(args []string, name string) string {
	for _, arg := range args {
		if value, ok := strings.CutPrefix(arg, "--"+name+"="); ok {
			return value
		}
	}
	return ""
}

func demoSubscriptionFor(args []string) (demoSubscription, error) {
	want := demoArg(args, "subscription")
	for _, s := range demoSubscriptions {
		if want == "" || want == s.id || want == s.name {
			return s, nil
		}
	}
	return demoSubscription{}, fmt.Errorf("ERROR: Subscription '%s' not found.", want)
}

func demoNotFound(kind, name string) error {
	return fmt.Errorf("ERROR: (ResourceNotFound) The Resource 'Microsoft.App/%s/%s' was not found.", kind, name)
}

var (
	demoJobName   = regexp.MustCompile(`JobName =~ ("(?:[^"\\]|\\.)*")`)
	demoExecution = regexp.MustCompile(`Replica == ("(?:[^"\\]|\\.)*")`)
)

func demoQuoted(re *regexp.Regexp, query string) string {
	m := re.FindStringSubmatch(query)
	if m == nil {
		return ""
	}
	s, _ := strconv.Unquote(m[1])
	return s
}

// demoSlow makes demo calls take about as long as quick Azure CLI calls, so
// loading states show as they do against Azure. Tests turn it off.
var demoSlow = true

func demoLatency(ctx context.Context, args []string) error {
	if !demoSlow {
		return ctx.Err()
	}
	delay := 150*time.Millisecond + time.Duration(demoHash(args, time.Now().UnixNano())%350)*time.Millisecond
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-time.After(delay):
		return nil
	}
}

// demoAzureOutput answers one JSON Azure CLI call.
func demoAzureOutput(ctx context.Context, args []string) ([]byte, bool, error) {
	if err := demoLatency(ctx, args); err != nil {
		return nil, false, err
	}
	data, err := demoAzureJSON(args, time.Now().UTC())
	if err != nil {
		return nil, false, err
	}
	out, err := json.Marshal(data)
	return out, false, err
}

func demoAzureJSON(args []string, now time.Time) (any, error) {
	type obj = map[string]any
	command := strings.Join(args[:min(len(args), 4)], " ")
	if command == "account list" {
		var accounts []obj
		for i, s := range demoSubscriptions {
			accounts = append(accounts, obj{"name": s.name, "id": s.id, "isDefault": i == 0})
		}
		return accounts, nil
	}
	sub, err := demoSubscriptionFor(args)
	if err != nil {
		return nil, err
	}
	resource := func(kind, name, group string, containers []string) obj {
		var cs []obj
		for _, c := range containers {
			cs = append(cs, obj{"name": c, "image": "demoshop.azurecr.io/" + name + ":2026.11." + strconv.Itoa(int(demoHash(name)%28+1))})
		}
		return obj{
			"name": name, "resourceGroup": group,
			"id":         fmt.Sprintf("/subscriptions/%s/resourceGroups/%s/providers/Microsoft.App/%s/%s", sub.id, group, kind, name),
			"properties": obj{"template": obj{"containers": cs}},
		}
	}
	environment := func(group string) string {
		return fmt.Sprintf("/subscriptions/%s/resourceGroups/%s/providers/Microsoft.App/managedEnvironments/%s-env", sub.id, group, group)
	}
	switch {
	case strings.HasPrefix(command, "containerapp list"):
		var rows []obj
		for _, a := range sub.apps {
			rows = append(rows, resource("containerApps", a.name, a.group, a.containers))
		}
		return rows, nil
	case strings.HasPrefix(command, "webapp list"):
		return []obj{{"name": demoWebApp.name, "resourceGroup": demoWebApp.group}}, nil
	case strings.HasPrefix(command, "containerapp job list"):
		var rows []obj
		for _, j := range sub.jobs {
			rows = append(rows, resource("jobs", j.name, j.group, j.containers))
		}
		return rows, nil
	case command == "containerapp job execution list":
		j, ok := sub.job(demoArg(args, "name"))
		if !ok {
			return nil, demoNotFound("jobs", demoArg(args, "name"))
		}
		var rows []obj
		for i, run := range j.executions(now) {
			if i >= j.listed {
				break
			}
			props := obj{"status": run.status, "startTime": run.start.Format(time.RFC3339)}
			if run.status != "Running" {
				props["endTime"] = run.start.Add(4 * time.Minute).Format(time.RFC3339)
			}
			rows = append(rows, obj{"name": run.name, "properties": props})
		}
		return rows, nil
	case command == "containerapp job show --name="+demoArg(args, "name"):
		j, ok := sub.job(demoArg(args, "name"))
		if !ok {
			return nil, demoNotFound("jobs", demoArg(args, "name"))
		}
		return environment(j.group), nil
	case command == "containerapp env show --ids="+demoArg(args, "ids"):
		id := demoArg(args, "ids")
		return obj{
			"workspace":     fmt.Sprintf("%08x-7c1d-4e2a-9b3f-%012x", uint32(demoHash(id)), demoHash(id, "ws")>>16),
			"defaultDomain": "proud-" + demoSuffix(demoHash(id), 6) + ".japaneast.azurecontainerapps.io",
		}, nil
	case command == "monitor log-analytics query --workspace="+demoArg(args, "workspace"):
		return demoQuery(sub, demoArg(args, "analytics-query"), now)
	}
	return nil, fmt.Errorf("ERROR: 'azlogtail --demo' does not simulate 'az %s'", strings.Join(args, " "))
}

func demoQuery(sub demoSubscription, query string, now time.Time) (any, error) {
	type obj = map[string]any
	j, ok := sub.job(demoQuoted(demoJobName, query))
	if !ok {
		return []obj{}, nil
	}
	runs := j.executions(now)
	if strings.Contains(query, "summarize FirstLog") {
		var rows []obj
		for _, run := range runs {
			rows = append(rows, obj{"Name": run.name, "FirstLog": run.start.Add(2 * time.Second).Format(time.RFC3339Nano),
				"LastLog": run.start.Add(3*time.Minute + 51*time.Second).Format(time.RFC3339Nano)})
		}
		return rows, nil
	}
	execution := demoQuoted(demoExecution, query)
	for _, run := range runs {
		if run.name != execution {
			continue
		}
		logs := j.logs(run, now)
		logs = logs[max(0, len(logs)-historyLines):]
		rows := make([]obj, 0, len(logs))
		for _, l := range logs {
			rows = append(rows, obj{"TimeGenerated": l.time.Format(time.RFC3339Nano), "ContainerName": l.container, "Replica": run.replica, "Log": l.log})
		}
		return rows, nil
	}
	return []obj{}, nil
}

// demoAzureStream answers the live log commands for the demo resources.
func demoAzureStream(ctx context.Context, args []string, events chan<- streamEvent) error {
	if err := demoLatency(ctx, args); err != nil {
		return nil
	}
	sub, err := demoSubscriptionFor(args)
	if err != nil {
		return err
	}
	name, container := demoArg(args, "name"), demoArg(args, "container")
	if len(args) > 0 && args[0] == "webapp" {
		if name != demoWebApp.name {
			return fmt.Errorf("App Service web app %q not found", name)
		}
		g := newDemoGen(demoHash(name, time.Now().UnixNano()), time.Now().UTC().Add(-5*time.Minute), demoWebApp.containers)
		return g.follow(ctx, demoWebApp.containers[0], func(_ time.Time, line string) bool {
			return sendEvent(ctx, events, streamEvent{entry: parseLog(line)})
		}, func(int) { g.appStep(demoWebApp) })
	}
	send := func(t time.Time, line string) bool {
		envelope, _ := json.Marshal(map[string]string{"TimeStamp": t.Format(time.RFC3339Nano), "Log": line})
		return sendEvent(ctx, events, streamEvent{entry: parseLog(string(envelope))})
	}
	if len(args) > 1 && args[1] == "job" {
		j, ok := sub.job(name)
		if !ok {
			return fmt.Errorf("az log stream failed before the first log: %s", demoNotFound("jobs", name))
		}
		runs := j.executions(time.Now().UTC())
		if len(runs) == 0 || runs[0].status != "Running" {
			return errNoLiveExecution
		}
		if container == "" {
			container = j.containers[0]
		}
		g := newDemoGen(demoHash(runs[0].name), runs[0].start, j.containers)
		g.startJob(j)
		return g.follow(ctx, container, send, func(i int) { g.jobStep(j, i) })
	}
	a, ok := sub.app(name)
	if !ok {
		return fmt.Errorf("az log stream failed before the first log: %s", demoNotFound("containerApps", name))
	}
	g := newDemoGen(demoHash(name, time.Now().UnixNano()), time.Now().UTC().Add(-5*time.Minute), a.containers)
	return g.follow(ctx, a.containers[0], send, func(int) { g.appStep(a) })
}

// follow sends the last 50 lines written so far at once, as the Azure CLI
// does with --tail 50, then new lines as they are written.
func (g *demoGen) follow(ctx context.Context, container string, send func(time.Time, string) bool, step func(int)) error {
	i := 0
	for g.t.Before(time.Now()) {
		step(i)
		i++
	}
	var backlog []demoRow
	for _, row := range g.rows {
		if row.container == container {
			backlog = append(backlog, row)
		}
	}
	for _, row := range backlog[max(0, len(backlog)-50):] {
		if !send(row.time, row.log) {
			return nil
		}
	}
	sent := len(g.rows)
	for {
		step(i)
		i++
		for _, row := range g.rows[sent:] {
			if row.container != container {
				continue
			}
			select {
			case <-ctx.Done():
				return nil
			case <-time.After(time.Until(row.time)):
			}
			if !send(row.time, row.log) {
				return nil
			}
		}
		sent = len(g.rows)
	}
}

// demoGen writes plausible console output for one container group.
type demoGen struct {
	r          *rand.Rand
	t          time.Time
	containers []string
	rows       []demoRow
}

func newDemoGen(seed uint64, start time.Time, containers []string) *demoGen {
	return &demoGen{r: rand.New(rand.NewPCG(seed, seed>>7)), t: start, containers: containers}
}

func (g *demoGen) tick(maxMillis int) {
	g.t = g.t.Add(time.Duration(20+g.r.IntN(maxMillis)) * time.Millisecond)
}

func (g *demoGen) emit(container int, line string) {
	g.rows = append(g.rows, demoRow{time: g.t, container: g.containers[min(container, len(g.containers)-1)], log: line})
}

// log writes one structured JSON line with its fields in a stable order.
func (g *demoGen) log(level, msg string, kv ...any) {
	g.tick(900)
	var b strings.Builder
	b.WriteString(`{"time":`)
	writeJSON(&b, g.t.Format(time.RFC3339Nano))
	b.WriteString(`,"level":`)
	writeJSON(&b, level)
	b.WriteString(`,"msg":`)
	writeJSON(&b, msg)
	for i := 0; i+1 < len(kv); i += 2 {
		b.WriteString(",")
		writeJSON(&b, kv[i])
		b.WriteString(":")
		writeJSON(&b, kv[i+1])
	}
	b.WriteString("}")
	g.emit(0, b.String())
}

func writeJSON(b *strings.Builder, v any) {
	data, _ := json.Marshal(v)
	b.Write(data)
}

// text writes one plain-text line, such as a Python logging record.
func (g *demoGen) text(container int, format string, a ...any) {
	g.tick(900)
	g.emit(container, fmt.Sprintf(format, a...))
}

func (g *demoGen) pick(options ...string) string { return options[g.r.IntN(len(options))] }

func (g *demoGen) id() string { return demoSuffix(g.r.Uint64(), 12) }

func (g *demoGen) traceback(lines ...string) {
	for _, line := range lines {
		g.tick(3)
		g.emit(0, line)
	}
}

func (g *demoGen) startJob(j demoJob) {
	g.log("info", "starting job", "job", j.name, "version", "2026.11."+strconv.Itoa(int(demoHash(j.name)%28+1)), "replica_timeout_s", 1800)
	switch j.profile {
	case "etl", "ml":
		g.text(0, "%s INFO %s.main: loaded config from /app/config/%s.yaml", g.pyTime(), j.profile, j.name)
		if len(j.containers) > 1 {
			g.text(1, "%s\tinfo\tservice@v0.112.0/service.go:143\tStarting otelcol-contrib...\t{\"Version\": \"0.112.0\", \"NumCPU\": 2}", g.t.Format(time.RFC3339Nano))
		}
	default:
		g.log("info", "connected to database", "host", "shop-db.postgres.database.azure.com", "pool_size", 10)
	}
}

func (g *demoGen) pyTime() string { return g.t.Format("2006-01-02 15:04:05,000") }

func (g *demoGen) jobStep(j demoJob, i int) {
	switch j.profile {
	case "billing":
		account := 10000 + g.r.IntN(90000)
		g.log("debug", "loading usage", "account_id", account, "duration_ms", 3+g.r.IntN(80),
			"sql", fmt.Sprintf("SELECT u.meter_id, sum(u.quantity) AS quantity\nFROM usage_records u\nWHERE u.account_id = %d\n  AND u.recorded_at >= date_trunc('month', now())\nGROUP BY u.meter_id", account))
		if g.r.IntN(8) == 0 {
			g.log("warn", "payment provider slow, retrying", "provider", "stripe", "attempt", 2, "latency_ms", 2400+g.r.IntN(3000))
		}
		g.log("info", "invoice created", "account_id", account, "invoice_id", "in_"+g.id(), "amount", float64(g.r.IntN(500000))/100, "currency", "JPY")
	case "export":
		g.log("info", "exported batch", "batch", i+1, "rows", 5000, "blob", fmt.Sprintf("exports/invoices/%s/part-%04d.csv.gz", g.t.Format("2006-01-02"), i+1), "bytes", 180000+g.r.IntN(90000))
	case "sync":
		g.log("info", "fetched page from ERP", "page", i+1, "skus", 200, "duration_ms", 300+g.r.IntN(900))
		if g.r.IntN(5) == 0 {
			g.log("warn", "stock mismatch", "sku", fmt.Sprintf("SKU-%06d", g.r.IntN(999999)), "erp", g.r.IntN(40), "storefront", g.r.IntN(40))
		}
		g.log("info", "upserted inventory", "page", i+1, "updated", g.r.IntN(200), "unchanged", g.r.IntN(200))
	case "reconcile":
		g.log("debug", "matching settlements", "duration_ms", 40+g.r.IntN(600), "rows", g.r.IntN(3000),
			"sql", "UPDATE orders o\nSET    payment_state = 'settled',\n       settled_at = s.settled_at\nFROM   settlements s\nWHERE  s.order_id = o.id\n  AND  o.payment_state = 'captured'\n  AND  s.batch_id = $1")
		if g.r.IntN(4) == 0 {
			g.log("warn", "amount mismatch", "order_id", fmt.Sprintf("ord_%s", g.id()), "expected", 12800, "settled", 12300, "diff", 500)
		}
	case "reindex":
		g.log("info", "indexed documents", "index", "products-v7", "batch", i+1, "docs", 1000, "failed", 0, "took_ms", 400+g.r.IntN(800))
	case "email":
		g.log("info", "sent digests", "batch", i+1, "sent", 500, "bounced", g.r.IntN(4))
		if g.r.IntN(6) == 0 {
			g.log("warn", "SMTP rate limited", "provider", "sendgrid", "retry_after_s", 30)
		}
	case "images":
		blob := fmt.Sprintf("uploads/products/%s.jpg", g.id())
		g.log("info", "received blob event", "blob", blob, "size_bytes", 200000+g.r.IntN(5000000))
		g.log("info", "wrote thumbnails", "blob", blob, "sizes", "128,512,1024", "duration_ms", 80+g.r.IntN(700))
	case "etl":
		table := g.pick("orders", "order_items", "customers", "payments", "inventory_events")
		g.text(0, "%s INFO etl.extract: extracted %d rows from %s (watermark=%s)", g.pyTime(), g.r.IntN(200000), table, g.t.Add(-3*time.Hour).Format(time.RFC3339))
		g.text(0, "%s INFO etl.load: merged into dwh.%s in %.1fs", g.pyTime(), table, 2+g.r.Float64()*30)
		if i%3 == 0 && len(j.containers) > 1 {
			g.text(1, "%s\tinfo\tMetrics\t{\"kind\": \"exporter\", \"data_type\": \"metrics\", \"name\": \"azuremonitor\", \"#metrics\": %d}", g.t.Format(time.RFC3339Nano), 40+g.r.IntN(80))
		}
	case "ml":
		g.text(0, "%s INFO features.build: computed %s for %d users", g.pyTime(), g.pick("recency", "frequency", "basket_affinity", "churn_score"), 100000+g.r.IntN(400000))
	case "dbmaint":
		table := g.pick("orders", "order_items", "usage_records", "audit_logs", "sessions")
		g.log("info", "vacuum analyze", "table", table, "duration_ms", 1000+g.r.IntN(60000), "sql", "VACUUM (ANALYZE, VERBOSE) public."+table)
		if g.r.IntN(5) == 0 {
			g.log("warn", "index bloat above threshold", "index", table+"_pkey", "bloat_pct", 30+g.r.IntN(40))
		}
	case "cleanup":
		g.log("info", "deleted expired sessions", "deleted", g.r.IntN(5000), "duration_ms", 20+g.r.IntN(400),
			"sql", "DELETE FROM sessions\nWHERE expires_at < now() - interval '1 day'\nLIMIT 5000")
	case "cert":
		domain := g.pick("www.demo-shop.example", "api.demo-shop.example", "admin.demo-shop.example")
		g.log("info", "checked certificate", "domain", domain, "expires_in_days", 20+g.r.IntN(60))
	}
}

func (g *demoGen) finishJob(j demoJob, failed bool) {
	if !failed {
		if len(j.containers) > 1 {
			g.text(1, "%s\tinfo\tservice@v0.112.0/service.go:276\tShutdown complete.", g.t.Format(time.RFC3339Nano))
		}
		g.log("info", "job completed", "job", j.name, "duration_s", int(g.t.Sub(g.rows[0].time).Seconds()))
		return
	}
	switch j.profile {
	case "etl", "ml":
		g.text(0, "%s ERROR %s.main: run failed", g.pyTime(), j.profile)
		g.traceback("Traceback (most recent call last):",
			`  File "/app/src/pipeline/run.py", line 88, in main`,
			`    frame = transform(extract(source), schema)`,
			`  File "/app/src/pipeline/transform.py", line 142, in transform`,
			`    merged = left.merge(right, on="customer_id", how="left")`,
			"MemoryError: Unable to allocate 3.41 GiB for an array with shape (457312, 1000) and data type float64")
	case "billing":
		g.log("error", "payment provider unavailable", "provider", "stripe", "status", 502, "attempt", 5,
			"error", "POST https://api.stripe.com/v1/invoices: 502 Bad Gateway", "request_id", "req_"+g.id())
	case "reconcile":
		g.log("error", "query failed", "error", "pq: canceling statement due to statement timeout", "duration_ms", 30000,
			"sql", "SELECT o.id, o.total, s.amount\nFROM orders o\nLEFT JOIN settlements s ON s.order_id = o.id\nWHERE o.created_at >= now() - interval '7 days'\nORDER BY o.created_at")
	default:
		g.log("error", "unexpected error", "error", "context deadline exceeded", "component", j.profile)
	}
	g.log("error", "job failed", "job", j.name, "exit_code", 1)
}

func (g *demoGen) appStep(a demoApp) {
	path := g.pick("/v1/orders", "/v1/orders/"+g.id(), "/v1/products", "/v1/products/search", "/v1/cart", "/v1/payments/intents", "/healthz")
	method := g.pick("GET", "GET", "GET", "POST", "PUT")
	status := 200
	switch n := g.r.IntN(60); {
	case n == 0:
		status = 500
	case n < 3:
		status = 404
	case n < 5:
		status = 429
	case method == "POST":
		status = 201
	}
	latency := 4 + g.r.IntN(120)
	if g.r.IntN(25) == 0 {
		latency = 900 + g.r.IntN(2500)
	}
	switch a.profile {
	case "web":
		g.tick(600)
		g.emit(0, fmt.Sprintf(`10.0.%d.%d - - [%s] "%s %s HTTP/1.1" %d %d %.3f "-" "%s"`, g.r.IntN(4), 2+g.r.IntN(250),
			g.t.Format("02/Jan/2006:15:04:05 -0700"), method, path, status, 200+g.r.IntN(20000), float64(latency)/1000,
			g.pick("Mozilla/5.0 (Macintosh; Intel Mac OS X 14_5)", "Mozilla/5.0 (iPhone; CPU iPhone OS 18_1 like Mac OS X)", "kube-probe/1.30")))
	case "worker":
		g.log("info", "processed message", "queue", g.pick("order-confirmations", "shipment-updates", "password-resets"),
			"message_id", g.id(), "duration_ms", latency, "delivery_count", 1)
		if status >= 500 {
			g.log("error", "failed to send notification", "channel", "email", "error", "smtp: 421 4.7.0 try again later", "delivery_count", 3)
		}
	default:
		level := "info"
		if status >= 500 {
			level = "error"
		} else if status == 429 || latency > 800 {
			level = "warn"
		}
		requestID := g.id()
		if latency > 800 {
			g.log("warn", "slow query", "request_id", requestID, "duration_ms", latency,
				"sql", "SELECT p.id, p.name, p.price, i.available\nFROM products p\nJOIN inventory i ON i.sku = p.sku\nWHERE p.category_id = $1\n  AND i.available > 0\nORDER BY p.popularity DESC\nLIMIT 50")
		}
		g.log(level, "request completed", "method", method, "path", path, "status", status, "duration_ms", latency, "request_id", requestID)
		if status >= 500 {
			g.log("error", "unhandled error", "request_id", requestID, "error", "dial tcp 10.0.3.14:6379: i/o timeout", "component", "cache")
		}
	}
}

// liveDemoOptions opens one demo Container App's live logs for --live-demo.
func liveDemoOptions(o options) options {
	sub := demoSubscriptions[0]
	o.app, o.group, o.subscription = "order-api", "shop-services", sub.id
	return o
}
