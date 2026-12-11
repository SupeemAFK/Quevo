package queue

import "time"

type JoinQueueInput struct {
	CustomerID     string
	BranchID       string
	ServiceID      string
	QueueID        string
	BusinessDate   time.Time
	RequestAnswers map[string]string
	documents      []ticketDocumentUpload
}

type CallNextInput struct {
	OperatorID   string
	BranchID     string
	ServiceID    string
	QueueID      string
	BusinessDate time.Time
}
