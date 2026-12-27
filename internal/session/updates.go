package session

// Notify is the default. Only an explicit opt-in can start an unattended install.
type UpdatePolicy string

const (
	Notify       UpdatePolicy = ""
	AutoWhenIdle UpdatePolicy = "auto"
	UpdatesOff   UpdatePolicy = "off"
)

type UpdateStatus string

const (
	Checking       UpdateStatus = "checking"
	Current        UpdateStatus = "current"
	Available      UpdateStatus = "available"
	WaitingForIdle UpdateStatus = "waiting"
	Installing     UpdateStatus = "installing"
	Updated        UpdateStatus = "updated"
	CheckFailed    UpdateStatus = "failed"
	ManualUpdate   UpdateStatus = "manual"
)

// Command identifies the installer that the server must revalidate before
// applying an update. Available releases without a command need a manual upgrade.
type HarnessUpdate struct {
	Status                                   UpdateStatus
	Policy                                   UpdatePolicy
	Version, Latest, Source, Command, Detail string
}

func (u HarnessUpdate) Pending() bool {
	return u.Status == Available || u.Status == WaitingForIdle || u.Status == Installing
}
