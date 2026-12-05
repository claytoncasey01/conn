package modules

func (s *Statuses) Waiting(name string) int { return s.running.Waiting(name) }
