package payment_service

import (
	"context"
	"testing"

	"Printf/backend_template/internal/globals"
	"github.com/cloudwego/hertz/pkg/app"

	"Printf/backend_template/biz/model/hertz/payment"
)

func TestPaymentService_AdminListPayment(t *testing.T) {
	if err := globals.Init(); err != nil {
		t.Skipf("skip: init globals failed: %v", err)
	}
	defer globals.Close()
	ctx := context.Background()
	c := app.NewContext(1)
	s := Get()
	req := &payment.AdminListPaymentReq{}
	resp, code := s.AdminListPayment(ctx, c, req)
	_ = resp
	_ = code
}

func TestPaymentService_AdminGetPayment(t *testing.T) {
	if err := globals.Init(); err != nil {
		t.Skipf("skip: init globals failed: %v", err)
	}
	defer globals.Close()
	ctx := context.Background()
	c := app.NewContext(1)
	s := Get()
	req := &payment.AdminGetPaymentReq{}
	resp, code := s.AdminGetPayment(ctx, c, req)
	_ = resp
	_ = code
}

func TestPaymentService_AdminListRefund(t *testing.T) {
	if err := globals.Init(); err != nil {
		t.Skipf("skip: init globals failed: %v", err)
	}
	defer globals.Close()
	ctx := context.Background()
	c := app.NewContext(1)
	s := Get()
	req := &payment.AdminListRefundReq{}
	resp, code := s.AdminListRefund(ctx, c, req)
	_ = resp
	_ = code
}

func TestPaymentService_AdminGetRefund(t *testing.T) {
	if err := globals.Init(); err != nil {
		t.Skipf("skip: init globals failed: %v", err)
	}
	defer globals.Close()
	ctx := context.Background()
	c := app.NewContext(1)
	s := Get()
	req := &payment.AdminGetRefundReq{}
	resp, code := s.AdminGetRefund(ctx, c, req)
	_ = resp
	_ = code
}

func TestPaymentService_AdminApproveRefund(t *testing.T) {
	if err := globals.Init(); err != nil {
		t.Skipf("skip: init globals failed: %v", err)
	}
	defer globals.Close()
	ctx := context.Background()
	c := app.NewContext(1)
	s := Get()
	req := &payment.AdminApproveRefundReq{}
	resp, code := s.AdminApproveRefund(ctx, c, req)
	_ = resp
	_ = code
}

func TestPaymentService_AdminRejectRefund(t *testing.T) {
	if err := globals.Init(); err != nil {
		t.Skipf("skip: init globals failed: %v", err)
	}
	defer globals.Close()
	ctx := context.Background()
	c := app.NewContext(1)
	s := Get()
	req := &payment.AdminRejectRefundReq{}
	resp, code := s.AdminRejectRefund(ctx, c, req)
	_ = resp
	_ = code
}

func TestPaymentService_AdminListTransactionRecord(t *testing.T) {
	if err := globals.Init(); err != nil {
		t.Skipf("skip: init globals failed: %v", err)
	}
	defer globals.Close()
	ctx := context.Background()
	c := app.NewContext(1)
	s := Get()
	req := &payment.AdminListTransactionRecordReq{}
	resp, code := s.AdminListTransactionRecord(ctx, c, req)
	_ = resp
	_ = code
}

func TestPaymentService_ListPayment(t *testing.T) {
	if err := globals.Init(); err != nil {
		t.Skipf("skip: init globals failed: %v", err)
	}
	defer globals.Close()
	ctx := context.Background()
	c := app.NewContext(1)
	s := Get()
	req := &payment.ListPaymentReq{}
	resp, code := s.ListPayment(ctx, c, req)
	_ = resp
	_ = code
}

func TestPaymentService_CreateRefund(t *testing.T) {
	if err := globals.Init(); err != nil {
		t.Skipf("skip: init globals failed: %v", err)
	}
	defer globals.Close()
	ctx := context.Background()
	c := app.NewContext(1)
	s := Get()
	req := &payment.CreateRefundReq{}
	resp, code := s.CreateRefund(ctx, c, req)
	_ = resp
	_ = code
}

func TestPaymentService_ListRefund(t *testing.T) {
	if err := globals.Init(); err != nil {
		t.Skipf("skip: init globals failed: %v", err)
	}
	defer globals.Close()
	ctx := context.Background()
	c := app.NewContext(1)
	s := Get()
	req := &payment.ListRefundReq{}
	resp, code := s.ListRefund(ctx, c, req)
	_ = resp
	_ = code
}

func TestPaymentService_ListTransactionRecord(t *testing.T) {
	if err := globals.Init(); err != nil {
		t.Skipf("skip: init globals failed: %v", err)
	}
	defer globals.Close()
	ctx := context.Background()
	c := app.NewContext(1)
	s := Get()
	req := &payment.ListTransactionRecordReq{}
	resp, code := s.ListTransactionRecord(ctx, c, req)
	_ = resp
	_ = code
}
