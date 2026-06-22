package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"math"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

const (
	address        = "127.0.0.1:3318"
	dataFile       = "data/orders.json"
	maxDistanceKM  = 30
	minCustomerLen = 2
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

type Store struct {
	mu     sync.Mutex
	orders []Order
	nextID int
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
		log.Fatalf("load orders: %v", err)
	}

	mux := http.NewServeMux()
	mux.HandleFunc("/api/rules", handleRules)
	mux.HandleFunc("/api/orders", store.handleOrders)
	mux.HandleFunc("/api/orders/", store.handleOrderByID)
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
	if len(parts) != 2 || parts[1] != "status" {
		writeError(w, http.StatusNotFound, "接口不存在")
		return
	}
	if r.Method != http.MethodPatch {
		writeError(w, http.StatusMethodNotAllowed, "仅支持 PATCH")
		return
	}
	var req UpdateStatusRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "请求体不是有效 JSON")
		return
	}
	order, err := s.updateStatus(parts[0], req)
	if err != nil {
		code := http.StatusBadRequest
		if errors.Is(err, os.ErrNotExist) {
			code = http.StatusNotFound
		}
		writeError(w, code, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, order)
}

func (s *Store) create(req CreateOrderRequest) (Order, error) {
	if err := validateOrder(req); err != nil {
		return Order{}, err
	}
	pricing, err := calculatePrice(req)
	if err != nil {
		return Order{}, err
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
	return order, s.saveLocked()
}

func (s *Store) list(status string) []Order {
	s.mu.Lock()
	defer s.mu.Unlock()

	orders := make([]Order, 0)
	for _, order := range s.orders {
		if status == "" || order.Status == status {
			orders = append(orders, order)
		}
	}
	sort.Slice(orders, func(i, j int) bool {
		return orders[i].CreatedAt > orders[j].CreatedAt
	})
	return orders
}

func (s *Store) updateStatus(id string, req UpdateStatusRequest) (Order, error) {
	next := strings.TrimSpace(req.Status)
	if next == "" {
		return Order{}, errors.New("请选择要更新的状态")
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	for i := range s.orders {
		if s.orders[i].ID != id {
			continue
		}
		if !canMoveTo(s.orders[i].Status, next) {
			return Order{}, fmt.Errorf("订单状态不能从%s更新为%s", s.orders[i].Status, next)
		}
		now := time.Now().Format(time.RFC3339)
		s.orders[i].Status = next
		s.orders[i].UpdatedAt = now
		s.orders[i].StatusLogs = append(s.orders[i].StatusLogs, StatusLog{
			Status:    next,
			Note:      strings.TrimSpace(req.Note),
			CreatedAt: now,
		})
		if err := s.saveLocked(); err != nil {
			return Order{}, err
		}
		return s.orders[i], nil
	}
	return Order{}, os.ErrNotExist
}

func (s *Store) load() error {
	s.mu.Lock()
	defer s.mu.Unlock()

	if err := os.MkdirAll(filepath.Dir(dataFile), 0755); err != nil {
		return err
	}
	data, err := os.ReadFile(dataFile)
	if errors.Is(err, os.ErrNotExist) {
		s.orders = []Order{}
		s.nextID = 0
		return s.saveLocked()
	}
	if err != nil {
		return err
	}
	if len(strings.TrimSpace(string(data))) == 0 {
		s.orders = []Order{}
		s.nextID = 0
		return nil
	}
	if err := json.Unmarshal(data, &s.orders); err != nil {
		return err
	}
	for _, order := range s.orders {
		var n int
		if _, err := fmt.Sscanf(order.ID, "LD%06d", &n); err == nil && n > s.nextID {
			s.nextID = n
		}
	}
	return nil
}

func (s *Store) saveLocked() error {
	data, err := json.MarshalIndent(s.orders, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(dataFile, data, 0644)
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
	if req.DistanceKM <= 0 || req.DistanceKM > maxDistanceKM {
		return fmt.Errorf("收送距离必须大于 0 且不超过 %d 公里", maxDistanceKM)
	}
	if strings.TrimSpace(req.PaymentMethod) == "" {
		return errors.New("请选择付款方式")
	}
	if len(req.Items) == 0 {
		return errors.New("至少选择一个洗涤项目")
	}
	for _, item := range req.Items {
		if item.Quantity <= 0 {
			return errors.New("洗涤项目数量必须大于 0")
		}
		if _, ok := itemRule(item.Code); !ok {
			return fmt.Errorf("洗涤项目不存在：%s", item.Code)
		}
	}
	return nil
}

func calculatePrice(req CreateOrderRequest) (PriceBreakdown, error) {
	lines := make([]PriceLine, 0, len(req.Items))
	var subtotal float64
	for _, item := range req.Items {
		rule, ok := itemRule(item.Code)
		if !ok {
			return PriceBreakdown{}, fmt.Errorf("洗涤项目不存在：%s", item.Code)
		}
		amount := round2(rule.UnitPrice * item.Quantity)
		subtotal += amount
		lines = append(lines, PriceLine{
			Code:      rule.Code,
			Name:      rule.Name,
			Quantity:  round2(item.Quantity),
			Unit:      rule.Unit,
			UnitPrice: rule.UnitPrice,
			Amount:    amount,
		})
	}

	extraDistance := math.Max(0, req.DistanceKM-rules.FreeDistanceKM)
	pickupFee := rules.BasePickupFee + extraDistance*rules.ExtraKmFee
	rushFee := 0.0
	if req.Rush {
		rushFee = rules.RushFee
	}
	subtotal = round2(subtotal)
	pickupFee = round2(pickupFee)
	total := round2(subtotal + pickupFee + rushFee)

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
