package fleet

import "fmt"

// Activity is what a node is doing for an update at the moment.
type Activity string

const (
	Idle      Activity = ""
	Building  Activity = "building"
	Sending   Activity = "sending"
	Receiving Activity = "receiving"
	Switching Activity = "switching"
)

func ParseActivity(name string) (Activity, error) {
	switch activity := Activity(name); activity {
	case Idle, Building, Sending, Receiving, Switching:
		return activity, nil
	default:
		return "", fmt.Errorf("unknown activity %q", name)
	}
}
