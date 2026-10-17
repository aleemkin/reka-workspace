package postgres

type Job struct {
	Pool            string
	ID              string
	Kind            string
	Payload         []byte
	TenantID        string
	TaskVersion     string
	AIConfiguration string
	ClaimToken      string
}
