package core

// TaskID is the stable identity of a scheduled event, used for cancellation
// (Cancel) and replay matching (FrontierEvent.TaskID). TaskIDs are minted
// from the scheduler's seq counter; ScheduleOptions.TaskID re-schedules a
// Retry/Periodic chain under the same ID in ScheduleAtEx / ScheduleInEx.
type TaskID uint64

// TaskHandle is a cancellation-capable reference to a scheduled event. The
// zero TaskHandle is invalid (returned only when a nil Event is passed to
// ScheduleAt / ScheduleIn). Callers must not race Cancel with the scheduler's
// pop loop.
type TaskHandle struct {
	id TaskID
}

// ID returns the underlying TaskID. Stable across re-runs with the same seed.
func (h TaskHandle) ID() TaskID { return h.id }

// NewTaskHandle creates a TaskHandle from a TaskID. This is used by
// sub-packages (core/task, core/simclock) that mint their own TaskIDs
// for chain cancellation.
func NewTaskHandle(id TaskID) TaskHandle { return TaskHandle{id: id} }
