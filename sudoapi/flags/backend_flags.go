package flags

import (
	"github.com/KiloProjects/kilonova/domain/config"
)

var (
	ImportantUpdatesWebhook = config.GenSecretFlag[string]("admin.important_webhook", "", "Webhook URL for audit log-level events")
	VerboseUpdatesWebhook   = config.GenSecretFlag[string]("admin.verbose_webhook", "", "Webhook URL for verbose platform information")

	EmailBranding = config.GenFlag("admin.mailer.branding", "", "Site name in emails, if different from the one on the site")

	SignupEnabled = config.GenFlag("feature.platform.signup", true, "Manual signup")
)

// DB
var (
	MaxSessionCount = config.GenFlag[int]("behavior.sessions.max_concurrent", 10, "Maximum number of sessions a user can have in total")
)

// captcha
var (
	CaptchaEnabled      = config.GenFlag("feature.captcha.enabled", false, "Enable prompting for CAPTCHAs")
	CaptchaTriggerCount = config.GenFlag("feature.captcha.min_trigger", 10, "Maximum number of sign ups from an ip in 10 minutes before all requests trigger a CAPTCHA")
)

// virtual contests
var (
	NormalUserVirtualContests = config.GenFlag[bool]("behavior.contests.anyone_virtual", false, "Anyone can create virtual contests")
	NormalUserVCLimit         = config.GenFlag[int]("behavior.contests.normal_user_max_day", 10, "Number of maximum contests a non-proposer can create per day")
)

// discord
var (
	// ProposerRoleID = config.GenFlag("integrations.discord.role_ids.proposer", "", "asdf")

	ProblemAnnouncementChannel = config.GenFlag("integrations.discord.publish_announcement_channel", "", "Discord channel to announce new problems")
)

var (
	ExternalResourcesEnabled = config.GenFlag("feature.external_resources.enabled", true, "External resources availability on this instance")
)

// domain/signals. Neither depends on the other.
var (
	SignalsEnabled = config.GenFlag("feature.signals.enabled", false, "Record activity data (first views, focused time, reveals) for estimating problem difficulty and ratings")
	SignalsVotes   = config.GenFlag("feature.signals.votes", false, "Ask users how difficult a problem was after they solve or attempt it")
)

var (
	LockdownProblemEditor = config.GenFlag("behavior.problems.lockdown_published", false, "Lockdown published problems such that only admins can edit them")
)

var (
	UserCanChangeNames = config.GenFlag("feature.username_changes.enabled", true, "Anyone can change their usernames")
)

var (
	SubForEveryoneConfig    = config.GenFlag("behavior.everyone_subs", true, "Anyone can view others' source code")
	SubForEveryoneBlacklist = config.GenFlag("behavior.everyone_subs.blacklist", []int{}, "Blacklist of problems where nobody should see eachother's source code")

	PastesEnabled = config.GenFlag("feature.pastes.enabled", true, "Pastes")

	LimitedSubCount = config.GenFlag[int]("behavior.submissions.max_viewing_count", 9999, "Maximum number of submissions to count on subs page. Set to < 0 to disable")
)

var (
	WaitingSubLimit    = config.GenFlag[int]("behavior.submissions.user_max_waiting", 5, "Maximum number of unfinished submissions in the eval queue (for a single user)")
	TotalSubLimit      = config.GenFlag[int]("behavior.submissions.user_max_minute", 20, "Maximum number of submissions uploaded per minute (for a single user with verified email)")
	UnverifiedSubLimit = config.GenFlag[int]("behavior.submissions.user_max_unverified", 5, "Maximum number of submissions uploaded per minute (for a single user with unverified email)")

	SourceSizeWhitelist = config.GenFlag("behavior.submissions.source_size_whitelist", []string{}, "Usernames that can bypass the problem source code size limit")

	RestrictedLanguages     = config.GenFlag("behavior.submissions.restricted_languages", []string{"lean", "nasm"}, "Internal names of languages only admins and whitelisted users can submit in")
	RestrictedLanguageUsers = config.GenFlag("behavior.submissions.restricted_language_users", []string{}, "Usernames that can submit in restricted languages")
)

// eval/grader
var (
	GraderMaxSubmissions = config.GenFlag[int]("behavior.grader.max_concurrent_submissions", 0, "Submissions evaluated at the same time (0 = as many as the grader has sandboxes, 1 = one by one)")
	GraderPreemption     = config.GenFlag("behavior.grader.preemption", true, "Interrupt speculative test runs when a run that is needed finds no free sandbox")
)

// eval/customrun
var (
	CustomRunsEnabled       = config.GenFlag("feature.custom_executions.enabled", false, "Let users run programs in the sandbox without a submission")
	CustomRunsPageUsers     = config.GenFlag("behavior.custom_executions.page_users", []string{}, "Usernames that can use the custom executions page besides admins (the API is open to every logged-in user)")
	CustomRunsPerMinute     = config.GenFlag[int]("behavior.custom_executions.user_max_minute", 5, "Custom executions a user can create per minute (0 = no limit)")
	CustomRunsMaxConcurrent = config.GenFlag[int]("behavior.custom_executions.max_concurrent", 2, "Custom executions compiling or running at the same time")
	CustomRunsDeadline      = config.GenFlag[int]("behavior.custom_executions.deadline_seconds", 30, "Seconds after its creation when a custom execution expires (ten times this for admins and problem editors)")
	CustomRunsMaxTime       = config.GenFlag[int]("behavior.custom_executions.max_time_limit", 5, "Largest time limit (seconds) of a custom execution")
	CustomRunsMaxInputKB    = config.GenFlag[int]("behavior.custom_executions.max_input_kb", 1024, "Largest input (KB) of a custom execution")
	CustomRunsMaxOutputKB   = config.GenFlag[int]("behavior.custom_executions.max_output_kb", 64, "Largest file (KB) a program can write in a custom execution, its output included")
)

var TestMaxMemKB = config.GenFlag("eval.test_max_mem_kb", 1048576, "Maximum memory limit (KB) a problem may request per test")
