package instance

func AcquireAs(folder string, uid int) (*Lock, error) { return acquire(folder, uid) }

func RunningAs(folder string, uid int) (Holder, bool, error) { return running(folder, uid) }
