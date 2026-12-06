package core

// The scheduler's first task: back up the devices every night.  It is added once to a configuration that never had it (SchedSeeded), so
// a task the operator deleted or changed stays so.  Each node does its own devices (the ones it pulls) at a time of its own in the hour.
func seedSchedule(s *Settings) {
	if s.SchedSeeded {
		return
	}
	s.SchedSeeded = true
	for _, t := range s.Schedule {
		if t.Action == "backup_devices" {
			return
		}
	}
	t := SchedTask{ID: "backup_devices", Name: "Back up the devices", Action: "backup_devices", Freq: "daily", At: "02:00:00", Until: "03:00"}
	if t.Validate() == nil {
		s.Schedule = append(s.Schedule, t)
	}
}
