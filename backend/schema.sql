CREATE TABLE laundry_price_items (
  code VARCHAR(32) PRIMARY KEY,
  name VARCHAR(80) NOT NULL,
  unit_price DECIMAL(10,2) NOT NULL CHECK (unit_price >= 0),
  unit VARCHAR(16) NOT NULL,
  enabled BOOLEAN NOT NULL DEFAULT TRUE
);

CREATE TABLE laundry_orders (
  id VARCHAR(16) PRIMARY KEY,
  customer_name VARCHAR(40) NOT NULL,
  phone VARCHAR(30) NOT NULL,
  address VARCHAR(160) NOT NULL,
  distance_km DECIMAL(8,2) NOT NULL CHECK (distance_km > 0),
  rush BOOLEAN NOT NULL DEFAULT FALSE,
  payment_method VARCHAR(20) NOT NULL,
  status VARCHAR(20) NOT NULL,
  subtotal DECIMAL(10,2) NOT NULL CHECK (subtotal >= 0),
  pickup_fee DECIMAL(10,2) NOT NULL CHECK (pickup_fee >= 0),
  rush_fee DECIMAL(10,2) NOT NULL CHECK (rush_fee >= 0),
  total_amount DECIMAL(10,2) NOT NULL CHECK (total_amount >= 0),
  created_at TIMESTAMP NOT NULL,
  updated_at TIMESTAMP NOT NULL
);

CREATE INDEX idx_laundry_orders_status ON laundry_orders(status);
CREATE INDEX idx_laundry_orders_created_at ON laundry_orders(created_at);
CREATE INDEX idx_laundry_orders_phone ON laundry_orders(phone);

CREATE TABLE laundry_order_items (
  id BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  order_id VARCHAR(16) NOT NULL,
  item_code VARCHAR(32) NOT NULL,
  item_name VARCHAR(80) NOT NULL,
  quantity DECIMAL(10,2) NOT NULL CHECK (quantity > 0),
  unit VARCHAR(16) NOT NULL,
  unit_price DECIMAL(10,2) NOT NULL CHECK (unit_price >= 0),
  amount DECIMAL(10,2) NOT NULL CHECK (amount >= 0),
  CONSTRAINT fk_laundry_order_items_order FOREIGN KEY (order_id) REFERENCES laundry_orders(id),
  CONSTRAINT fk_laundry_order_items_price FOREIGN KEY (item_code) REFERENCES laundry_price_items(code)
);

CREATE INDEX idx_laundry_order_items_order_id ON laundry_order_items(order_id);

CREATE TABLE laundry_order_status_logs (
  id BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  order_id VARCHAR(16) NOT NULL,
  status VARCHAR(20) NOT NULL,
  note VARCHAR(200),
  created_at TIMESTAMP NOT NULL,
  CONSTRAINT fk_laundry_status_logs_order FOREIGN KEY (order_id) REFERENCES laundry_orders(id)
);

CREATE INDEX idx_laundry_status_logs_order_id ON laundry_order_status_logs(order_id);

INSERT INTO laundry_price_items (code, name, unit_price, unit, enabled) VALUES
  ('shirt', '衬衫水洗熨烫', 18.00, '件', TRUE),
  ('suit', '西装干洗', 58.00, '套', TRUE),
  ('coat', '大衣清洗', 88.00, '件', TRUE),
  ('bedding', '四件套清洗', 45.00, '套', TRUE),
  ('curtain', '窗帘清洗', 16.00, '公斤', TRUE),
  ('shoe', '鞋靴护理', 39.00, '双', TRUE);

CREATE TABLE laundry_refunds (
  id VARCHAR(16) PRIMARY KEY,
  order_id VARCHAR(16) NOT NULL,
  amount DECIMAL(10,2) NOT NULL CHECK (amount > 0),
  reason VARCHAR(500) NOT NULL,
  status VARCHAR(20) NOT NULL DEFAULT '待处理',
  created_at TIMESTAMP NOT NULL,
  processed_at TIMESTAMP,
  process_note VARCHAR(200),
  CONSTRAINT fk_laundry_refunds_order FOREIGN KEY (order_id) REFERENCES laundry_orders(id),
  CONSTRAINT chk_laundry_refunds_status CHECK (status IN ('待处理', '已确认', '已驳回'))
);

CREATE INDEX idx_laundry_refunds_order_id ON laundry_refunds(order_id);
CREATE INDEX idx_laundry_refunds_status ON laundry_refunds(status);
