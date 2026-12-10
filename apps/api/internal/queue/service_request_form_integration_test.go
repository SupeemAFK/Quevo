//go:build integration

package queue

import (
	"errors"
	"reflect"
	"strings"
	"testing"

	"example.com/quevo/apps/api/internal/platform/database"
	"github.com/google/uuid"
)

func TestServiceRequestFormAnswersAndIsolation(t *testing.T) {
	ctx, db, sqlDB := newSeededPostgresDB(t)
	if _, err := database.SeedDemo(ctx, db, database.SeedCredentials{
		CustomerPasswordHash: "customer-hash", OperatorPasswordHash: "operator-hash", ManagerPasswordHash: "manager-hash",
	}, nil); err != nil {
		t.Fatal(err)
	}
	repo := NewRepository(db)
	managerID, branchID, serviceID := database.DemoManagerID, database.DemoBranchID, database.DemoServiceID
	fields := []ServiceRequestFieldInput{
		{Label: "Visit reason", Type: "single_select", Required: true, Options: []string{"Open", "Update"}},
		{Label: "Short note", Type: "short_text"},
	}
	if _, err := repo.SaveServiceRequestForm(ctx, managerID, uuid.NewString(), serviceID, fields); !errors.Is(err, ErrManagerForbidden) {
		t.Fatalf("cross-branch form write err = %v", err)
	}
	if _, err := repo.SaveServiceRequestForm(ctx, managerID, branchID, serviceID,
		[]ServiceRequestFieldInput{{Label: "Files", Type: "upload"}}); !errors.Is(err, ErrInvalidServiceForm) {
		t.Fatalf("unsupported form field err = %v", err)
	}
	form, err := repo.SaveServiceRequestForm(ctx, managerID, branchID, serviceID, fields)
	if err != nil || len(form.Fields) != 2 {
		t.Fatalf("saved form = %+v, err = %v", form, err)
	}
	reason, note := form.Fields[0].ID, form.Fields[1].ID
	join := JoinQueueInput{BranchID: branchID, ServiceID: serviceID, CustomerID: database.DemoCustomerID}
	for _, answers := range []map[string]string{
		nil, {reason: "Unknown"}, {reason: "Open", note: strings.Repeat("é", 201)}, {reason: "Open", uuid.NewString(): "Other service"},
	} {
		join.RequestAnswers = answers
		if _, err := repo.JoinQueue(ctx, join); !errors.Is(err, ErrInvalidServiceAnswers) {
			t.Fatalf("invalid answers enabled join: %v", err)
		}
	}
	newService, err := repo.CreateManagedService(ctx, managerID, branchID, "Other service")
	if err != nil {
		t.Fatal(err)
	}
	if err := repo.CreateQueue(ctx, managerID, branchID, newService.ID, "Other queue"); err != nil {
		t.Fatal(err)
	}
	services, err := repo.ListAvailableServices(ctx, branchID)
	if err != nil {
		t.Fatal(err)
	}
	for _, service := range services {
		if service.ID == serviceID && !reflect.DeepEqual(service.RequestFields, form.Fields) {
			t.Fatalf("available service request fields = %+v", service.RequestFields)
		}
		if service.ID == newService.ID {
			if len(service.RequestFields) != 0 {
				t.Fatalf("new service inherited fields: %+v", service.RequestFields)
			}
			if _, err := repo.JoinQueue(ctx, JoinQueueInput{
				BranchID: branchID, ServiceID: service.ID, QueueID: service.Queues[0].ID, CustomerID: database.DemoCustomerID,
				RequestAnswers: map[string]string{reason: "Open"},
			}); !errors.Is(err, ErrInvalidServiceAnswers) {
				t.Fatalf("other service accepted field ID: %v", err)
			}
		}
	}

	join.RequestAnswers = map[string]string{reason: "Open", note: " A short note "}
	waiting, err := repo.JoinQueue(ctx, join)
	want := []ServiceRequestAnswer{{Label: "Visit reason", Value: "Open"}, {Label: "Short note", Value: "A short note"}}
	if err != nil || waiting.TicketNumber != "1" || !reflect.DeepEqual(waiting.RequestAnswers, want) {
		t.Fatalf("joined ticket = %+v, err = %v", waiting, err)
	}
	queue, err := repo.GetOperatorQueueByQueue(ctx, database.DemoOperatorID, branchID, serviceID)
	if err != nil || len(queue.Waiting) != 1 || len(queue.Waiting[0].RequestAnswers) != 0 {
		t.Fatalf("operator queue before assignment = %+v, err = %v", queue, err)
	}
	if _, err := repo.SaveServiceRequestForm(ctx, managerID, branchID, serviceID, []ServiceRequestFieldInput{fields[1], fields[0]}); err != nil {
		t.Fatal(err)
	}
	reordered, err := repo.GetServiceRequestForm(ctx, managerID, branchID, serviceID)
	if err != nil || reordered.Fields[0].Label != "Short note" || reordered.Fields[1].Label != "Visit reason" {
		t.Fatalf("saved order = %+v, err = %v", reordered, err)
	}
	ownerView, err := repo.FindCustomerTicket(ctx, database.DemoCustomerID, waiting.ID)
	if err != nil || !reflect.DeepEqual(ownerView.RequestAnswers, want) {
		t.Fatalf("customer's answer snapshot = %+v, err = %v", ownerView.RequestAnswers, err)
	}
	if _, err := repo.FindCustomerTicket(ctx, managerID, waiting.ID); !errors.Is(err, ErrTicketNotFound) {
		t.Fatalf("non-owner access err = %v", err)
	}
	claimed, found, err := repo.CallNext(ctx, CallNextInput{BranchID: branchID, QueueID: serviceID, OperatorID: database.DemoOperatorID})
	if err != nil || !found || !reflect.DeepEqual(claimed.RequestAnswers, want) {
		t.Fatalf("claimed ticket answers = %+v, found = %t, err = %v", claimed.RequestAnswers, found, err)
	}
	queue, err = repo.GetOperatorQueueByQueue(ctx, database.DemoOperatorID, branchID, serviceID)
	if err != nil || queue.Current == nil || !reflect.DeepEqual(queue.Current.RequestAnswers, want) {
		t.Fatalf("assigned operator queue = %+v, err = %v", queue, err)
	}
	otherOperator := uuid.NewString()
	if _, err := sqlDB.ExecContext(ctx, "INSERT INTO users (id,role,display_name,email,password_hash) VALUES ($1,'OPERATOR','Unassigned',$2,'hash')", otherOperator, otherOperator+"@example.test"); err != nil {
		t.Fatal(err)
	}
	if _, err := repo.GetOperatorQueueByQueue(ctx, otherOperator, branchID, serviceID); !errors.Is(err, ErrQueueUnauthorized) {
		t.Fatalf("unassigned operator queue err = %v", err)
	}
}
