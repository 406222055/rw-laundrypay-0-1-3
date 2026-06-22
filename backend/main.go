package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"math"
	"net/http"
	"os"
	"sort"
	"strings"
	"sync"
	"time"
)

const (
	address          = "127.0.0.1:3318"
	dataDir          = "data"
	ordersFile       = "data/orders.json"
	refundsFile      = "data/refunds.json"
	maxDistanceKM    = 30
	minCustomerLen   = 2
	maxQuantity      = 10000
	maxLineItems     = 100
	maxDecimalPlaces = 2
	maxTotalAmount   = 1000000
	refundMaxDecimal = 2
)

type ServiceItem struct {
	Code      string  `json:"code"`
	Name      string  `json:"name"`
	UnitPrice float64 `json:"unitPrice"`
	Unit      string  `json:"unit"`
}

type PriceRule struct {
	Items          []ServiceItem `json:"items"`
	BasePickupFee  float64       `json:"basePickupFee"`
	FreeDistanceKM float64       `json:"freeDistanceKm"`
	ExtraKmFee     float64       `json:"extraKmFee"`
	RushFee        float64       `json:"rushFee"`
	MaxDistanceKM  float64       `json:"maxDistanceKm"`
}

type OrderItem struct {
	Code     string  `json:"code"`
	Quantity float64 `json:"quantity"`
}

type CreateOrderRequest struct {
	CustomerName  string      `json:"customerName"`
	Phone         string      `json:"phone"`
	Address       string      `json:"address"`
	DistanceKM    float64     `json:"distanceKm"`
	Rush          bool        `json:"rush"`
	PaymentMethod string      `json:"paymentMethod"`
	Items         []OrderItem `json:"items"`
}

type UpdateStatusRequest struct {
	Status string `json:"status"`
	Note   string `json:"note"`
}

type PriceLine struct {
	Code      string  `json:"code"`
	Name      string  `json:"name"`
	Quantity  float64 `json:"quantity"`
	Unit      string  `json:"unit"`
	UnitPrice float64 `json:"unitPrice"`
	Amount    float64 `json:"amount"`
}

type PriceBreakdown struct {
	Lines       []PriceLine `json:"lines"`
	Subtotal    float64     `json:"subtotal"`
	PickupFee   float64     `json:"pickupFee"`
	RushFee     float64     `json:"rushFee"`
	TotalAmount float64     `json:"totalAmount"`
}

type StatusLog struct {
	Status    string `json:"status"`
	Note      string `json:"note"`
	CreatedAt string `json:"createdAt"`
}

type Order struct {
	ID            string         `json:"id"`
	CustomerName  string         `json:"customerName"`
	Phone         string         `json:"phone"`
	Address       string         `json:"address"`
	DistanceKM    float64        `json:"distanceKm"`
	Rush          bool           `json:"rush"`
	PaymentMethod string         `json:"paymentMethod"`
	Status        string         `json:"status"`
	Items         []OrderItem    `json:"items"`
	Pricing       PriceBreakdown `json:"pricing"`
	StatusLogs    []StatusLog    `json:"statusLogs"`
	CreatedAt     string         `json:"createdAt"`
	UpdatedAt     string         `json:"updatedAt"`
}

type Refund struct {
	ID          string  `json:"id"`
	OrderID     string  `json:"orderId"`
	Amount      float64 `json:"amount"`
	Reason      string  `json:"reason"`
	Status      string  `json:"status"`
	CreatedAt   string  `json:"createdAt"`
	ProcessedAt string  `json:"processedAt,omitempty"`
	ProcessNote string  `json:"processNote,omitempty"`
}

type CreateRefundRequest struct {
	OrderID string  `json:"orderId"`
	Amount  float64 `json:"amount"`
	Reason  string  `json:"reason"`
}

type ProcessRefundRequest struct {
	Status string `json:"status"`
	Note   string `json:"note"`
}

type OrderResponse struct {
	Order
	RefundStatus          string   `json:"refundStatus"`
	ConfirmedRefundAmount float64  `json:"confirmedRefundAmount"`
	RemainingAmount       float64  `json:"remainingAmount"`
	Refunds               []Refund `json:"refunds,omitempty"`
}

type TodayStats struct {
	OrderCount      int     `json:"orderCount"`
	TotalIncome     float64 `json:"totalIncome"`
	RefundDeduction float64 `json:"refundDeduction"`
	PendingRefund   float64 `json:"pendingRefund"`
	NetIncome       float64 `json:"netIncome"`
}

type Store struct {
	mu           sync.Mutex
	orders       []Order
	refunds      []Refund
	nextID       int
	nextRefundID int
}

var (
	rules = PriceRule{
		Items: []ServiceItem{
			{Code: "shirt", Name: "衬衫水洗熨烫", UnitPrice: 18, Unit: "件"},
			{Code: "suit", Name: "西装干洗", UnitPrice: 58, Unit: "套"},
			{Code: "coat", Name: "大衣清洗", UnitPrice: 88, Unit: "件"},
			{Code: "bedding", Name: "四件套清洗", UnitPrice: 45, Unit: "套"},
			{Code: "curtain", Name: "窗帘清洗", UnitPrice: 16, Unit: "公斤"},
			{Code: "shoe", Name: "鞋靴护理", UnitPrice: 39, Unit: "双"},
		},
		BasePickupFee:  12,
		FreeDistanceKM: 3,
		ExtraKmFee:     2.5,
		RushFee:        20,
		MaxDistanceKM:  maxDistanceKM,
	}
	statusFlow = map[string][]string{
		"待收件": {"已收件", "已取消"},
		"已收件": {"洗涤中", "已取消"},
		"洗涤中": {"待配送"},
		"待配送": {"已完成"},
		"已完成": {},
		"已取消": {},
	}
)

func main() {
	store := &Store{}
	if err := store.load(); err != nil {
		log.Fatalf("load data: %v", err)
	}

	mux := http.NewServeMux()
	mux.HandleFunc("/api/rules", handleRules)
	mux.HandleFunc("/api/orders", store.handleOrders)
	mux.HandleFunc("/api/orders/preview", store.handleOrderPreview)
	mux.HandleFunc("/api/orders/", store.handleOrderByID)
	mux.HandleFunc("/api/refunds", store.handleRefunds)
	mux.HandleFunc("/api/refunds/", store.handleRefundByID)
	mux.HandleFunc("/api/stats/today", store.handleTodayStats)
	mux.Handle("/", http.FileServer(http.Dir("../frontend")))

	log.Printf("rw-laundrypay listening on http://%s", address)
	if err := http.ListenAndServe(address, withCORS(mux)); err != nil {
		log.Fatal(err)
	}
}

func handleRules(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeError(w, http.StatusMethodNotAllowed, "仅支持 GET")
		return
	}
	writeJSON(w, http.StatusOK, rules)
}

func (s *Store) handleOrderPreview(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "仅支持 POST")
		return
	}
	var req CreateOrderRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "请求体不是有效 JSON")
		return
	}
	pricing, err := calculatePrice(req)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, pricing)
}

func (s *Store) handleOrders(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		status := strings.TrimSpace(r.URL.Query().Get("status"))
		orders := s.list(status)
		writeJSON(w, http.StatusOK, orders)
	case http.MethodPost:
		var req CreateOrderRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeError(w, http.StatusBadRequest, "请求体不是有效 JSON")
			return
		}
		order, err := s.create(req)
		if err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		writeJSON(w, http.StatusCreated, order)
	default:
		writeError(w, http.StatusMethodNotAllowed, "仅支持 GET 或 POST")
	}
}

func (s *Store) handleOrderByID(w http.ResponseWriter, r *http.Request) {
	path := strings.TrimPrefix(r.URL.Path, "/api/orders/")
	parts := strings.Split(strings.Trim(path, "/"), "/")
	id := parts[0]

	switch {
	case len(parts) == 1 && r.Method == http.MethodGet:
		resp, err := s.getOrderByID(id)
		if err != nil {
			code := http.StatusNotFound
			if !errors.Is(err, os.ErrNotExist) {
				code = http.StatusBadRequest
			}
			writeError(w, code, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, resp)
	case len(parts) == 2 && parts[1] == "status" && r.Method == http.MethodPatch:
		var req UpdateStatusRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeError(w, http.StatusBadRequest, "请求体不是有效 JSON")
			return
		}
		order, err := s.updateStatus(id, req)
		if err != nil {
			code := http.StatusBadRequest
			if errors.Is(err, os.ErrNotExist) {
				code = http.StatusNotFound
			}
			writeError(w, code, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, order)
	default:
		writeError(w, http.StatusNotFound, "接口不存在")
	}
}

func (s *Store) handleRefunds(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		status := strings.TrimSpace(r.URL.Query().Get("status"))
		refunds := s.listRefunds(status)
		writeJSON(w, http.StatusOK, refunds)
	case http.MethodPost:
		var req CreateRefundRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeError(w, http.StatusBadRequest, "请求体不是有效 JSON")
			return
		}
		refund, err := s.createRefund(req)
		if err != nil {
			code := http.StatusBadRequest
			if errors.Is(err, os.ErrNotExist) {
				code = http.StatusNotFound
			}
			writeError(w, code, err.Error())
			return
		}
		writeJSON(w, http.StatusCreated, refund)
	default:
		writeError(w, http.StatusMethodNotAllowed, "仅支持 GET 或 POST")
	}
}

func (s *Store) handleRefundByID(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPatch {
		writeError(w, http.StatusMethodNotAllowed, "仅支持 PATCH")
		return
	}
	id := strings.TrimPrefix(r.URL.Path, "/api/refunds/")
	id = strings.Trim(id, "/")
	if id == "" {
		writeError(w, http.StatusNotFound, "退款编号不能为空")
		return
	}
	var req ProcessRefundRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "请求体不是有效 JSON")
		return
	}
	refund, err := s.processRefund(id, req)
	if err != nil {
		code := http.StatusBadRequest
		if errors.Is(err, os.ErrNotExist) {
			code = http.StatusNotFound
		}
		writeError(w, code, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, refund)
}

func (s *Store) handleTodayStats(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeError(w, http.StatusMethodNotAllowed, "仅支持 GET")
		return
	}
	stats := s.computeTodayStats()
	writeJSON(w, http.StatusOK, stats)
}

func (s *Store) create(req CreateOrderRequest) (OrderResponse, error) {
	if err := validateOrder(req); err != nil {
		return OrderResponse{}, err
	}
	pricing, err := calculatePrice(req)
	if err != nil {
		return OrderResponse{}, err
	}

	now := time.Now().Format(time.RFC3339)
	s.mu.Lock()
	defer s.mu.Unlock()

	s.nextID++
	order := Order{
		ID:            fmt.Sprintf("LD%06d", s.nextID),
		CustomerName:  strings.TrimSpace(req.CustomerName),
		Phone:         strings.TrimSpace(req.Phone),
		Address:       strings.TrimSpace(req.Address),
		DistanceKM:    round2(req.DistanceKM),
		Rush:          req.Rush,
		PaymentMethod: strings.TrimSpace(req.PaymentMethod),
		Status:        "待收件",
		Items:         req.Items,
		Pricing:       pricing,
		StatusLogs: []StatusLog{{
			Status:    "待收件",
			Note:      "订单已创建",
			CreatedAt: now,
		}},
		CreatedAt: now,
		UpdatedAt: now,
	}
	s.orders = append(s.orders, order)
	if err := s.saveOrdersLocked(); err != nil {
		return OrderResponse{}, err
	}
	return OrderResponse{
		Order:                 order,
		RefundStatus:          "none",
		ConfirmedRefundAmount: 0,
		RemainingAmount:       order.Pricing.TotalAmount,
	}, nil
}

func (s *Store) list(status string) []OrderResponse {
	s.mu.Lock()
	defer s.mu.Unlock()

	refundMap := s.buildRefundMapLocked()

	result := make([]OrderResponse, 0)
	for _, order := range s.orders {
		if status != "" && order.Status != status {
			continue
		}
		resp := OrderResponse{Order: order}
		if summary, ok := refundMap[order.ID]; ok {
			resp.RefundStatus = summary.Status
			resp.ConfirmedRefundAmount = summary.ConfirmedRefundAmount
		} else {
			resp.RefundStatus = "none"
		}
		remaining := round2(order.Pricing.TotalAmount - resp.ConfirmedRefundAmount)
		if remaining < 0 {
			remaining = 0
		}
		resp.RemainingAmount = remaining
		result = append(result, resp)
	}
	sort.Slice(result, func(i, j int) bool {
		return result[i].CreatedAt > result[j].CreatedAt
	})
	return result
}

func (s *Store) getOrderByID(id string) (OrderResponse, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	for _, order := range s.orders {
		if order.ID != id {
			continue
		}
		orderRefunds := make([]Refund, 0)
		for _, rf := range s.refunds {
			if rf.OrderID == id {
				orderRefunds = append(orderRefunds, rf)
			}
		}
		sort.Slice(orderRefunds, func(i, j int) bool {
			return orderRefunds[i].CreatedAt > orderRefunds[j].CreatedAt
		})

		confirmedTotal := 0.0
		for _, rf := range orderRefunds {
			if rf.Status == "已确认" {
				confirmedTotal = round2(confirmedTotal + rf.Amount)
			}
		}
		remaining := round2(order.Pricing.TotalAmount - confirmedTotal)
		if remaining < 0 {
			remaining = 0
		}

		resp := OrderResponse{
			Order:                 order,
			RefundStatus:          "none",
			ConfirmedRefundAmount: confirmedTotal,
			RemainingAmount:       remaining,
			Refunds:               orderRefunds,
		}
		if len(orderRefunds) > 0 {
			resp.RefundStatus = orderRefunds[0].Status
		}
		return resp, nil
	}
	return OrderResponse{}, os.ErrNotExist
}

func (s *Store) updateStatus(id string, req UpdateStatusRequest) (OrderResponse, error) {
	next := strings.TrimSpace(req.Status)
	if next == "" {
		return OrderResponse{}, errors.New("请选择要更新的状态")
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	for i := range s.orders {
		if s.orders[i].ID != id {
			continue
		}
		if !canMoveTo(s.orders[i].Status, next) {
			return OrderResponse{}, fmt.Errorf("订单状态不能从%s更新为%s", s.orders[i].Status, next)
		}
		now := time.Now().Format(time.RFC3339)
		s.orders[i].Status = next
		s.orders[i].UpdatedAt = now
		s.orders[i].StatusLogs = append(s.orders[i].StatusLogs, StatusLog{
			Status:    next,
			Note:      strings.TrimSpace(req.Note),
			CreatedAt: now,
		})
		if err := s.saveOrdersLocked(); err != nil {
			return OrderResponse{}, err
		}
		orderRefunds := make([]Refund, 0)
		for _, rf := range s.refunds {
			if rf.OrderID == id {
				orderRefunds = append(orderRefunds, rf)
			}
		}
		sort.Slice(orderRefunds, func(i, j int) bool {
			return orderRefunds[i].CreatedAt > orderRefunds[j].CreatedAt
		})
		confirmedTotal := 0.0
		for _, rf := range orderRefunds {
			if rf.Status == "已确认" {
				confirmedTotal = round2(confirmedTotal + rf.Amount)
			}
		}
		remaining := round2(s.orders[i].Pricing.TotalAmount - confirmedTotal)
		if remaining < 0 {
			remaining = 0
		}
		resp := OrderResponse{
			Order:                 s.orders[i],
			RefundStatus:          "none",
			ConfirmedRefundAmount: confirmedTotal,
			RemainingAmount:       remaining,
			Refunds:               orderRefunds,
		}
		if len(orderRefunds) > 0 {
			resp.RefundStatus = orderRefunds[0].Status
		}
		return resp, nil
	}
	return OrderResponse{}, os.ErrNotExist
}

func (s *Store) createRefund(req CreateRefundRequest) (Refund, error) {
	orderID := strings.TrimSpace(req.OrderID)
	reason := strings.TrimSpace(req.Reason)
	if orderID == "" {
		return Refund{}, errors.New("订单编号不能为空")
	}
	if reason == "" {
		return Refund{}, errors.New("退款原因不能为空")
	}
	if math.IsNaN(req.Amount) || math.IsInf(req.Amount, 0) {
		return Refund{}, errors.New("退款金额不是有效数值")
	}
	amount := round2(req.Amount)
	if amount <= 0 {
		return Refund{}, errors.New("退款金额必须大于 0")
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	var targetOrder *Order
	for i := range s.orders {
		if s.orders[i].ID == orderID {
			targetOrder = &s.orders[i]
			break
		}
	}
	if targetOrder == nil {
		return Refund{}, os.ErrNotExist
	}
	if targetOrder.Status != "已完成" {
		return Refund{}, errors.New("只有已完成的订单才能申请退款")
	}

	var confirmedRefundTotal float64
	for _, rf := range s.refunds {
		if rf.OrderID == orderID && rf.Status == "已确认" {
			confirmedRefundTotal = round2(confirmedRefundTotal + rf.Amount)
		}
	}
	remainingAmount := round2(targetOrder.Pricing.TotalAmount - confirmedRefundTotal)
	if remainingAmount <= 0 {
		return Refund{}, errors.New("该订单已全额退款，无法再申请")
	}
	if amount > remainingAmount {
		return Refund{}, fmt.Errorf("退款金额不能超过可退款余额 ¥%.2f", remainingAmount)
	}

	for _, rf := range s.refunds {
		if rf.OrderID == orderID && rf.Status == "待处理" {
			return Refund{}, errors.New("该订单已存在待处理的退款申请")
		}
	}

	now := time.Now().Format(time.RFC3339)
	s.nextRefundID++
	refund := Refund{
		ID:        fmt.Sprintf("RF%06d", s.nextRefundID),
		OrderID:   orderID,
		Amount:    amount,
		Reason:    reason,
		Status:    "待处理",
		CreatedAt: now,
	}
	s.refunds = append(s.refunds, refund)
	if err := s.saveRefundsLocked(); err != nil {
		return Refund{}, err
	}
	return refund, nil
}

func (s *Store) listRefunds(status string) []Refund {
	s.mu.Lock()
	defer s.mu.Unlock()

	result := make([]Refund, 0)
	for _, rf := range s.refunds {
		if status != "" && rf.Status != status {
			continue
		}
		result = append(result, rf)
	}
	sort.Slice(result, func(i, j int) bool {
		return result[i].CreatedAt > result[j].CreatedAt
	})
	return result
}

func (s *Store) processRefund(id string, req ProcessRefundRequest) (Refund, error) {
	newStatus := strings.TrimSpace(req.Status)
	if newStatus != "已确认" && newStatus != "已驳回" {
		return Refund{}, errors.New("退款状态只能更新为已确认或已驳回")
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	for i := range s.refunds {
		if s.refunds[i].ID != id {
			continue
		}
		if s.refunds[i].Status != "待处理" {
			return Refund{}, errors.New("该退款申请已处理，无法再次操作")
		}
		now := time.Now().Format(time.RFC3339)
		s.refunds[i].Status = newStatus
		s.refunds[i].ProcessedAt = now
		s.refunds[i].ProcessNote = strings.TrimSpace(req.Note)
		if err := s.saveRefundsLocked(); err != nil {
			return Refund{}, err
		}
		return s.refunds[i], nil
	}
	return Refund{}, os.ErrNotExist
}

func (s *Store) computeTodayStats() TodayStats {
	s.mu.Lock()
	defer s.mu.Unlock()

	today := time.Now().Format("2006-01-02")
	var orderCount int
	var totalIncome float64
	for _, order := range s.orders {
		if strings.HasPrefix(order.CreatedAt, today) {
			orderCount++
		}
		if order.Status == "已完成" {
			completedToday := false
			for _, sl := range order.StatusLogs {
				if sl.Status == "已完成" && strings.HasPrefix(sl.CreatedAt, today) {
					completedToday = true
					break
				}
			}
			if completedToday {
				totalIncome += order.Pricing.TotalAmount
			}
		}
	}

	var refundDeduction float64
	var pendingRefund float64
	for _, rf := range s.refunds {
		if rf.Status == "已确认" && rf.ProcessedAt != "" && strings.HasPrefix(rf.ProcessedAt, today) {
			refundDeduction += rf.Amount
		}
		if rf.Status == "待处理" && strings.HasPrefix(rf.CreatedAt, today) {
			pendingRefund += rf.Amount
		}
	}

	totalIncome = round2(totalIncome)
	refundDeduction = round2(refundDeduction)
	pendingRefund = round2(pendingRefund)
	return TodayStats{
		OrderCount:      orderCount,
		TotalIncome:     totalIncome,
		RefundDeduction: refundDeduction,
		PendingRefund:   pendingRefund,
		NetIncome:       round2(totalIncome - refundDeduction),
	}
}

type orderRefundSummary struct {
	Status                string
	ConfirmedRefundAmount float64
}

func (s *Store) buildRefundMapLocked() map[string]orderRefundSummary {
	type refundAgg struct {
		latest    Refund
		confirmed float64
	}
	agg := make(map[string]*refundAgg)
	for _, rf := range s.refunds {
		a, ok := agg[rf.OrderID]
		if !ok {
			a = &refundAgg{latest: rf}
			agg[rf.OrderID] = a
		}
		if rf.CreatedAt > a.latest.CreatedAt {
			a.latest = rf
		}
		if rf.Status == "已确认" {
			a.confirmed = round2(a.confirmed + rf.Amount)
		}
	}
	m := make(map[string]orderRefundSummary)
	for id, a := range agg {
		m[id] = orderRefundSummary{
			Status:                a.latest.Status,
			ConfirmedRefundAmount: a.confirmed,
		}
	}
	return m
}

func (s *Store) load() error {
	s.mu.Lock()
	defer s.mu.Unlock()

	if err := os.MkdirAll(dataDir, 0755); err != nil {
		return err
	}

	data, err := os.ReadFile(ordersFile)
	if errors.Is(err, os.ErrNotExist) {
		s.orders = []Order{}
		s.nextID = 0
		if err := s.saveOrdersLocked(); err != nil {
			return err
		}
	} else if err != nil {
		return err
	} else if len(strings.TrimSpace(string(data))) == 0 {
		s.orders = []Order{}
		s.nextID = 0
	} else if err := json.Unmarshal(data, &s.orders); err != nil {
		return err
	}
	for _, order := range s.orders {
		var n int
		if _, err := fmt.Sscanf(order.ID, "LD%06d", &n); err == nil && n > s.nextID {
			s.nextID = n
		}
	}

	rData, err := os.ReadFile(refundsFile)
	if errors.Is(err, os.ErrNotExist) {
		s.refunds = []Refund{}
		s.nextRefundID = 0
		if err := s.saveRefundsLocked(); err != nil {
			return err
		}
	} else if err != nil {
		return err
	} else if len(strings.TrimSpace(string(rData))) == 0 {
		s.refunds = []Refund{}
		s.nextRefundID = 0
	} else if err := json.Unmarshal(rData, &s.refunds); err != nil {
		return err
	}
	for _, rf := range s.refunds {
		var n int
		if _, err := fmt.Sscanf(rf.ID, "RF%06d", &n); err == nil && n > s.nextRefundID {
			s.nextRefundID = n
		}
	}

	return nil
}

func (s *Store) saveOrdersLocked() error {
	data, err := json.MarshalIndent(s.orders, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(ordersFile, data, 0644)
}

func (s *Store) saveRefundsLocked() error {
	data, err := json.MarshalIndent(s.refunds, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(refundsFile, data, 0644)
}

func validateOrder(req CreateOrderRequest) error {
	if len([]rune(strings.TrimSpace(req.CustomerName))) < minCustomerLen {
		return errors.New("客户姓名至少 2 个字符")
	}
	if len(strings.TrimSpace(req.Phone)) < 6 {
		return errors.New("联系电话至少 6 位")
	}
	if len([]rune(strings.TrimSpace(req.Address))) < 5 {
		return errors.New("收送地址至少 5 个字符")
	}
	if math.IsNaN(req.DistanceKM) || math.IsInf(req.DistanceKM, 0) {
		return errors.New("收送距离不是有效数值")
	}
	if req.DistanceKM <= 0 || round2(req.DistanceKM) > maxDistanceKM {
		return fmt.Errorf("收送距离必须大于 0 且不超过 %d 公里", maxDistanceKM)
	}
	if strings.TrimSpace(req.PaymentMethod) == "" {
		return errors.New("请选择付款方式")
	}
	if len(req.Items) == 0 {
		return errors.New("至少选择一个洗涤项目")
	}
	if len(req.Items) > maxLineItems {
		return fmt.Errorf("洗涤项目数量不能超过 %d", maxLineItems)
	}
	seen := make(map[string]bool)
	for _, item := range req.Items {
		if math.IsNaN(item.Quantity) || math.IsInf(item.Quantity, 0) {
			return fmt.Errorf("洗涤项目数量不是有效数值")
		}
		qty := round2(item.Quantity)
		if qty <= 0 {
			return errors.New("洗涤项目数量必须大于 0")
		}
		if qty > maxQuantity {
			return fmt.Errorf("洗涤项目数量不能超过 %d", maxQuantity)
		}
		if _, ok := itemRule(item.Code); !ok {
			return fmt.Errorf("洗涤项目不存在：%s", item.Code)
		}
		if seen[item.Code] {
			return fmt.Errorf("洗涤项目重复：%s", item.Code)
		}
		seen[item.Code] = true
	}
	return nil
}

func calculatePrice(req CreateOrderRequest) (PriceBreakdown, error) {
	if err := validateOrder(req); err != nil {
		return PriceBreakdown{}, err
	}

	lines := make([]PriceLine, 0, len(req.Items))
	var subtotal float64
	for _, item := range req.Items {
		rule, ok := itemRule(item.Code)
		if !ok {
			return PriceBreakdown{}, fmt.Errorf("洗涤项目不存在：%s", item.Code)
		}
		if rule.UnitPrice < 0 {
			return PriceBreakdown{}, fmt.Errorf("洗涤项目单价无效：%s", item.Code)
		}
		qty := round2(item.Quantity)
		amount := round2(rule.UnitPrice * qty)
		if amount < 0 {
			return PriceBreakdown{}, fmt.Errorf("洗涤项目金额计算异常：%s", item.Code)
		}
		subtotal = round2(subtotal + amount)
		lines = append(lines, PriceLine{
			Code:      rule.Code,
			Name:      rule.Name,
			Quantity:  qty,
			Unit:      rule.Unit,
			UnitPrice: rule.UnitPrice,
			Amount:    amount,
		})
	}

	extraDistance := math.Max(0, round2(req.DistanceKM)-rules.FreeDistanceKM)
	pickupFee := rules.BasePickupFee + extraDistance*rules.ExtraKmFee
	rushFee := 0.0
	if req.Rush {
		rushFee = rules.RushFee
	}
	subtotal = round2(subtotal)
	pickupFee = round2(pickupFee)
	rushFee = round2(rushFee)
	total := round2(subtotal + pickupFee + rushFee)

	if math.IsNaN(total) || math.IsInf(total, 0) || total < 0 {
		return PriceBreakdown{}, errors.New("金额计算异常")
	}
	if total > maxTotalAmount {
		return PriceBreakdown{}, fmt.Errorf("订单总金额超过上限 ¥%.2f", maxTotalAmount)
	}

	return PriceBreakdown{
		Lines:       lines,
		Subtotal:    subtotal,
		PickupFee:   pickupFee,
		RushFee:     rushFee,
		TotalAmount: total,
	}, nil
}

func itemRule(code string) (ServiceItem, bool) {
	for _, item := range rules.Items {
		if item.Code == code {
			return item, true
		}
	}
	return ServiceItem{}, false
}

func canMoveTo(current, next string) bool {
	for _, allowed := range statusFlow[current] {
		if allowed == next {
			return true
		}
	}
	return false
}

func withCORS(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Access-Control-Allow-Origin", "*")
		w.Header().Set("Access-Control-Allow-Methods", "GET,POST,PATCH,OPTIONS")
		w.Header().Set("Access-Control-Allow-Headers", "Content-Type")
		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeError(w http.ResponseWriter, status int, message string) {
	writeJSON(w, status, map[string]string{"error": message})
}

func round2(v float64) float64 {
	return math.Round(v*100) / 100
}
