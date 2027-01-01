package account

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/friendsofshopware/shopmon/api/internal/api"
	"github.com/friendsofshopware/shopmon/api/internal/database/queries"
)

const (
	taskCheck          = "check"
	taskScheduledTasks = "tasks"
	taskAccounts       = "accounts"

	froshPrefix = "frosh."
)

// checkAction names what to do about a check. The web app has a title and an
// explanation for every action; checks with the same action become one task.
type checkAction struct {
	name    string
	urgency string
}

var checkActions = map[string]checkAction{
	"shopware.env":                  {"productionMode", urgencySoon},
	"admin.worker":                  {"adminWorker", urgencySoon},
	"installer.web_installer":       {"webInstaller", urgencyToday},
	"https.certificate_expiry":      {"certificate", urgencyToday},
	"https.post_quantum":            {"postQuantum", urgencyLater},
	"aibots.blocked":                {"aiBots", urgencyLater},
	"uptime.blocked":                {"uptimeBlocked", urgencySoon},
	froshPrefix + "phpOutdated":     {"phpVersion", urgencySoon},
	froshPrefix + "mysqlOutdated":   {"databaseVersion", urgencySoon},
	froshPrefix + "PHP Version":     {"phpVersion", urgencySoon},
	froshPrefix + "MySQL Version":   {"databaseVersion", urgencySoon},
	froshPrefix + "MariaDB Version": {"databaseVersion", urgencySoon},

	// FroshTools identifies a check by its English label.
	froshPrefix + "WebProfilerBundle is active which leaks sensitive information":           {"webProfiler", urgencyToday},
	froshPrefix + "Kernel debug is active":                                                  {"kernelDebug", urgencyToday},
	froshPrefix + "HTML sanitizer is disabled":                                              {"htmlSanitizer", urgencyToday},
	froshPrefix + "Shopware installer":                                                      {"webInstaller", urgencyToday},
	froshPrefix + "Shop mode":                                                               {"productionMode", urgencySoon},
	froshPrefix + "Security updates":                                                        {"shopwareSupport", urgencySoon},
	froshPrefix + "Max-Execution-Time":                                                      {"phpSettings", urgencySoon},
	froshPrefix + "Memory-Limit":                                                            {"phpSettings", urgencySoon},
	froshPrefix + "Zend Opcache":                                                            {"opcache", urgencySoon},
	froshPrefix + "PCRE-Jit":                                                                {"phpSettings", urgencyLater},
	froshPrefix + "Open Queues":                                                             {"queueBacklog", urgencySoon},
	froshPrefix + "Symfony scheduler overdue":                                               {"symfonyScheduler", urgencySoon},
	froshPrefix + "System time offset":                                                      {"systemTime", urgencySoon},
	froshPrefix + "Composer autoloaders":                                                    {"autoloaders", urgencySoon},
	froshPrefix + "Composer conflicts repository":                                           {"composerConflicts", urgencyLater},
	froshPrefix + "MySQL Time Zone Support":                                                 {"databaseTimeZones", urgencyLater},
	froshPrefix + "Admin-Worker":                                                            {"adminWorker", urgencySoon},
	froshPrefix + "HTTP cache":                                                              {"httpCache", urgencySoon},
	froshPrefix + "The sync queue is not suitable for production environments":              {"syncQueue", urgencySoon},
	froshPrefix + "The queue storage in database does not scale well with multiple workers": {"databaseQueue", urgencyLater},
	froshPrefix + "Increment storage":                                                       {"incrementStorage", urgencyLater},
	froshPrefix + "Lock store":                                                              {"lockStore", urgencyLater},
	froshPrefix + "HTTP cache (cache.http) Redis adapter should be TagAware":                {"redisTagAware", urgencyLater},
	froshPrefix + "Fixed cache id":                                                          {"cacheId", urgencyLater},
	froshPrefix + "App URL external check":                                                  {"appUrlCheck", urgencyLater},
	froshPrefix + "MailVariables updates":                                                   {"mailVariables", urgencyLater},
	froshPrefix + "Sending mails over queue":                                                {"mailQueue", urgencyLater},
	froshPrefix + "BusinessEventHandler logging":                                            {"businessLog", urgencyLater},
	froshPrefix + "ionCube Loader can drastically decrease performance":                     {"ionCube", urgencyLater},
	froshPrefix + "MySQL session vars are set on each connect":                              {"sessionVariables", urgencyLater},
}

// actionFor returns the action for a check and the setting it is about, when
// the action covers several settings.
func actionFor(checkID string, isRed bool) (checkAction, string) {
	label := strings.TrimPrefix(checkID, froshPrefix)
	setting := ""
	action, known := checkActions[checkID]
	switch {
	case known && action.name == "phpSettings":
		setting = map[string]string{
			"Max-Execution-Time": "max_execution_time", "Memory-Limit": "memory_limit", "PCRE-Jit": "pcre.jit",
		}[label]
	case known:
	case strings.HasPrefix(label, "PHP value "):
		action, setting = checkAction{"phpSettings", urgencyLater}, strings.TrimPrefix(label, "PHP value ")
	case strings.HasPrefix(label, "MySQL value "):
		action, setting = checkAction{"databaseSettings", urgencyLater}, strings.TrimPrefix(label, "MySQL value ")
		if isRed {
			action.urgency = urgencySoon
		}
	case strings.HasPrefix(checkID, froshPrefix):
		// A check newer than this list. FroshTools also marks tuning as an error.
		action.urgency = urgencyLater
		if isRed {
			action.urgency = urgencySoon
		}
	case isRed:
		action.urgency = urgencyToday
	default:
		action.urgency = urgencySoon
	}
	return action, setting
}

// checkTasks groups open checks by what to do about them. FroshTools repeats
// some of Shopmon's own checks; those end up in the same task.
func checkTasks(rows []queries.ListDashboardChecksRow) ([]api.DashboardTask, error) {
	groups := make(map[string]*api.DashboardTask)
	var order []string
	for _, row := range rows {
		var params map[string]any
		if err := json.Unmarshal(row.Params, &params); err != nil {
			return nil, fmt.Errorf("decode check %s params: %w", row.CheckID, err)
		}
		detail := api.DashboardTaskDetail{
			EnvironmentId: int(row.EnvironmentID), Current: text(params["current"]), Recommended: text(params["recommended"]),
		}

		kind := taskCheck
		var action checkAction
		switch {
		case strings.HasPrefix(row.CheckID, "task."):
			kind, action.urgency, detail.Name = taskScheduledTasks, urgencySoon, text(params["name"])
		case row.CheckID == froshPrefix+"Scheduled tasks overdue":
			kind, action.urgency = taskScheduledTasks, urgencySoon
			detail = api.DashboardTaskDetail{EnvironmentId: detail.EnvironmentId}
		case strings.HasPrefix(row.CheckID, "account."):
			kind, action.urgency = taskAccounts, urgencySoon
			if row.IsRed {
				action.urgency = urgencyToday
			}
		default:
			action, detail.Name = actionFor(row.CheckID, row.IsRed)
			if action.name == "certificate" {
				detail.Current = text(params["expiresAt"])
			}
		}

		key := kind + "|" + action.name
		if kind == taskCheck && action.name == "" {
			key += row.CheckID + "|" + row.Message
			// The values differ per shop and are part of the text.
			if detail.Current != "" {
				key = kind + "|" + row.CheckID
			}
		}
		task, ok := groups[key]
		if !ok {
			created := newTask(kind, action.urgency)
			if kind == taskCheck {
				created.Action, created.CheckId, created.Message = action.name, row.CheckID, row.Message
				if row.MessageKey != "" {
					created.MessageKey = &row.MessageKey
				}
				delete(params, "current")
				delete(params, "recommended")
				if params != nil {
					created.Params = params
				}
			}
			task = &created
			groups[key] = task
			order = append(order, key)
		}
		if rank(urgencyOrder, action.urgency) < rank(urgencyOrder, task.Urgency) {
			task.Urgency = action.urgency
		}
		addDetail(task, detail)
	}

	tasks := make([]api.DashboardTask, 0, len(order))
	for _, key := range order {
		tasks = append(tasks, *groups[key])
	}
	return tasks, nil
}

// addDetail skips what the task already says about the shop. A detail without
// a name or value only marks the shop.
func addDetail(task *api.DashboardTask, detail api.DashboardTaskDetail) {
	bare := detail.Name == "" && detail.Current == "" && detail.Recommended == ""
	for i, existing := range task.Details {
		if existing.EnvironmentId != detail.EnvironmentId {
			continue
		}
		if existing == detail || bare {
			return
		}
		if existing.Name == "" && existing.Current == "" && existing.Recommended == "" {
			task.Details[i] = detail
			return
		}
	}
	task.Details = append(task.Details, detail)
}

func text(value any) string {
	s, _ := value.(string)
	return s
}
