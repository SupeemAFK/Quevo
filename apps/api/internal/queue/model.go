package queue

import (
	"database/sql"
	"time"
)

type Ticket struct {
	ID                       string
	BranchID                 string
	BranchName               string
	ServiceID                string
	ServiceName              string
	QueueID                  string
	QueueName                string
	BusinessDate             time.Time
	TicketNumber             string
	CustomerID               string
	AssignedOperatorID       sql.NullString
	Status                   string
	JoinedAt                 time.Time
	CalledAt                 sql.NullTime
	CancelledAt              sql.NullTime
	QueuePosition            sql.NullInt64
	EstimatedWaitMinutes     sql.NullInt64
	QueueCurrentBusinessDate bool
	FeedbackState            string
	RequestAnswers           []ServiceRequestAnswer `gorm:"column:service_request_answers;serializer:json"`
}

type ServiceQueue struct {
	ID   string `gorm:"column:id"`
	Name string `gorm:"column:name"`
	QueuePause
}

type AvailableService struct {
	ID               string                `gorm:"column:id"`
	BranchID         string                `gorm:"column:branch_id"`
	BranchName       string                `gorm:"column:branch_name"`
	Name             string                `gorm:"column:name"`
	Queues           []ServiceQueue        `gorm:"-"`
	RequestFields    []ServiceRequestField `gorm:"column:service_request_fields;serializer:json"`
	DocumentGuidance string
}
