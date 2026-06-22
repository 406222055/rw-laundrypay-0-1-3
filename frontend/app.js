const state = {
  rules: null,
  orders: [],
  refunds: [],
  filter: "",
  refundFilter: "",
  currentOrder: null,
};

const statuses = ["", "待收件", "已收件", "洗涤中", "待配送", "已完成", "已取消"];
const nextStatus = {
  待收件: ["已收件", "已取消"],
  已收件: ["洗涤中", "已取消"],
  洗涤中: ["待配送"],
  待配送: ["已完成"],
  已完成: [],
  已取消: [],
};
const refundStatuses = ["", "待处理", "已确认", "已驳回"];

const BOUNDS = {
  maxDistanceKm: 30,
  maxQuantity: 10000,
  maxLineItems: 100,
  maxTotalAmount: 1000000,
};

function round2(n) {
  return Math.round((Number(n) || 0) * 100) / 100;
}

function clamp(value, min, max) {
  const n = Number(value) || 0;
  if (Number.isNaN(n) || !Number.isFinite(n)) return min;
  return Math.min(Math.max(n, min), max);
}

function money(n) {
  return round2(n).toFixed(2);
}

const form = document.querySelector("#orderForm");
const itemList = document.querySelector("#itemList");
const priceLines = document.querySelector("#priceLines");
const totalAmount = document.querySelector("#totalAmount");
const formMessage = document.querySelector("#formMessage");
const ordersBox = document.querySelector("#orders");
const filters = document.querySelector("#filters");
const todayCount = document.querySelector("#todayCount");
const todayGross = document.querySelector("#todayGross");
const todayIncome = document.querySelector("#todayIncome");
const todayRefund = document.querySelector("#todayRefund");
const todayPending = document.querySelector("#todayPending");
const ruleText = document.querySelector("#ruleText");
const refundList = document.querySelector("#refundList");
const refundFilters = document.querySelector("#refundFilters");
const refundModal = document.querySelector("#refundModal");
const refundForm = document.querySelector("#refundForm");
const refundMessage = document.querySelector("#refundMessage");
const rfOrderId = document.querySelector("#rfOrderId");
const rfCustomer = document.querySelector("#rfCustomer");
const rfOrderAmount = document.querySelector("#rfOrderAmount");
const rfAmount = document.querySelector("#rfAmount");
const rfReason = document.querySelector("#rfReason");
const orderDetailModal = document.querySelector("#orderDetailModal");
const orderDetailBody = document.querySelector("#orderDetailBody");

async function boot() {
  state.rules = await api("/api/rules");
  renderRules();
  renderFilters();
  renderRefundFilters();
  attachNumericNormalizers();
  await Promise.all([loadOrders(), loadRefunds(), loadTodayStats()]);
  form.addEventListener("input", renderPrice);
  form.addEventListener("submit", createOrder);
  refundForm.addEventListener("submit", submitRefund);
  document.querySelector("#resetBtn").addEventListener("click", () => {
    form.reset();
    renderPrice();
    setMessage("");
  });
  document.querySelector("#closeRefundModal").addEventListener("click", closeRefundModal);
  refundModal.addEventListener("click", (e) => {
    if (e.target === refundModal) closeRefundModal();
  });
  document.querySelector("#closeOrderDetailModal").addEventListener("click", closeOrderDetail);
  orderDetailModal.addEventListener("click", (e) => {
    if (e.target === orderDetailModal) closeOrderDetail();
  });
}

function attachNumericNormalizers() {
  const normalize = (input) => {
    if (input.type !== "number") return;
    const min = input.min === "" ? -Infinity : Number(input.min);
    const max = input.max === "" ? Infinity : Number(input.max);
    const step = input.step === "" || input.step === "any" ? 1 : Number(input.step);
    const raw = Number(input.value);
    if (input.value === "" || Number.isNaN(raw) || !Number.isFinite(raw)) {
      return;
    }
    let clamped = clamp(raw, Number.isFinite(min) ? min : raw, Number.isFinite(max) ? max : raw);
    if (Number.isFinite(step) && step > 0) {
      const decimals = String(step).split(".")[1]?.length || 0;
      clamped = Number(clamped.toFixed(decimals));
    }
    if (clamped !== raw) {
      input.value = String(clamped);
    }
  };
  document.addEventListener("input", (e) => {
    if (e.target instanceof HTMLInputElement && e.target.type === "number") {
      normalize(e.target);
    }
  });
  document.addEventListener("blur", (e) => {
    if (e.target instanceof HTMLInputElement && e.target.type === "number") {
      normalize(e.target);
      renderPrice();
    }
  }, true);
}

async function api(url, options = {}) {
  const res = await fetch(url, {
    headers: { "Content-Type": "application/json" },
    ...options,
  });
  const data = await res.json();
  if (!res.ok) {
    throw new Error(data.error || "请求失败");
  }
  return data;
}

function renderRules() {
  itemList.innerHTML = state.rules.items
    .map(
      (item) => `
        <div class="item-row">
          <div>
            <div class="item-name">${item.name}</div>
            <div class="item-meta">¥${money(item.unitPrice)} / ${item.unit}</div>
          </div>
          <input data-code="${item.code}" type="number" min="0" step="1" value="0" aria-label="${item.name}数量" />
        </div>
      `
    )
    .join("");
  ruleText.textContent = `基础收送 ¥${money(state.rules.basePickupFee)}，${state.rules.freeDistanceKm} 公里内不加价，超出 ¥${money(state.rules.extraKmFee)}/公里`;
  renderPrice();
}

function renderFilters() {
  filters.innerHTML = statuses
    .map((status) => {
      const label = status || "全部";
      return `<button class="filter ${state.filter === status ? "active" : ""}" data-status="${status}" type="button">${label}</button>`;
    })
    .join("");
  filters.querySelectorAll("button").forEach((button) => {
    button.addEventListener("click", async () => {
      state.filter = button.dataset.status;
      renderFilters();
      await loadOrders();
    });
  });
}

function renderRefundFilters() {
  refundFilters.innerHTML = refundStatuses
    .map((status) => {
      const label = status || "全部";
      return `<button class="filter ${state.refundFilter === status ? "active" : ""}" data-status="${status}" type="button">${label}</button>`;
    })
    .join("");
  refundFilters.querySelectorAll("button").forEach((button) => {
    button.addEventListener("click", async () => {
      state.refundFilter = button.dataset.status;
      renderRefundFilters();
      await loadRefunds();
    });
  });
}

async function loadOrders() {
  const suffix = state.filter ? `?status=${encodeURIComponent(state.filter)}` : "";
  state.orders = await api(`/api/orders${suffix}`);
  renderOrders();
}

async function loadRefunds() {
  const suffix = state.refundFilter ? `?status=${encodeURIComponent(state.refundFilter)}` : "";
  state.refunds = await api(`/api/refunds${suffix}`);
  renderRefundList();
}

async function loadTodayStats() {
  try {
    const stats = await api("/api/stats/today");
    todayCount.textContent = stats.orderCount;
    todayGross.textContent = `¥${money(stats.totalIncome)}`;
    todayIncome.textContent = `¥${money(stats.netIncome)}`;
    todayRefund.textContent = stats.refundDeduction > 0 ? `-¥${money(stats.refundDeduction)}` : "-¥0.00";
    todayPending.textContent = stats.pendingRefund > 0 ? `¥${money(stats.pendingRefund)}` : "¥0.00";
  } catch {
    todayCount.textContent = "0";
    todayGross.textContent = "¥0.00";
    todayIncome.textContent = "¥0.00";
    todayRefund.textContent = "-¥0.00";
    todayPending.textContent = "¥0.00";
  }
}

function readForm() {
  const data = new FormData(form);
  const rawDistance = Number(data.get("distanceKm") || 0);
  const distanceKm = round2(clamp(rawDistance, 0, BOUNDS.maxDistanceKm));
  const items = Array.from(itemList.querySelectorAll("input"))
    .map((input) => {
      const rawQty = Number(input.value || 0);
      const quantity = round2(clamp(rawQty, 0, BOUNDS.maxQuantity));
      return {
        code: input.dataset.code,
        quantity,
      };
    })
    .filter((item) => item.quantity > 0);

  return {
    customerName: data.get("customerName").trim(),
    phone: data.get("phone").trim(),
    address: data.get("address").trim(),
    distanceKm,
    rush: data.get("rush") === "on",
    paymentMethod: data.get("paymentMethod"),
    items,
  };
}

function renderPrice() {
  if (!state.rules) return;
  const req = readForm();
  const lines = [];
  let subtotal = 0;
  req.items.forEach((item) => {
    const rule = state.rules.items.find((entry) => entry.code === item.code);
    if (!rule) return;
    const amount = round2(rule.unitPrice * item.quantity);
    subtotal = round2(subtotal + amount);
    lines.push(`<div class="line"><span>${rule.name} x ${item.quantity}${rule.unit}</span><strong>¥${money(amount)}</strong></div>`);
  });
  const extraDistance = Math.max(0, round2(req.distanceKm) - state.rules.freeDistanceKm);
  const pickupFee = round2(state.rules.basePickupFee + extraDistance * state.rules.extraKmFee);
  const rushFee = req.rush ? round2(state.rules.rushFee) : 0;
  const total = round2(round2(subtotal + pickupFee) + rushFee);

  priceLines.innerHTML = [
    ...lines,
    `<div class="line"><span>收送费</span><strong>¥${money(pickupFee)}</strong></div>`,
    req.rush ? `<div class="line"><span>加急费</span><strong>¥${money(rushFee)}</strong></div>` : "",
  ].join("");
  totalAmount.textContent = `¥${money(total)}`;
}

async function createOrder(event) {
  event.preventDefault();
  setMessage("");
  try {
    const req = readForm();
    const preview = await api("/api/orders/preview", {
      method: "POST",
      body: JSON.stringify(req),
    });
    if (!preview || typeof preview.totalAmount !== "number") {
      throw new Error("价格预览失败");
    }
    await api("/api/orders", {
      method: "POST",
      body: JSON.stringify(req),
    });
    form.reset();
    itemList.querySelectorAll("input").forEach((input) => {
      input.value = "0";
    });
    renderPrice();
    setMessage(`订单已创建，金额 ¥${money(preview.totalAmount)}`, true);
    await Promise.all([loadOrders(), loadTodayStats()]);
  } catch (error) {
    setMessage(error.message);
  }
}

async function updateStatus(id, status) {
  try {
    await api(`/api/orders/${id}/status`, {
      method: "PATCH",
      body: JSON.stringify({ status, note: `前台更新为${status}` }),
    });
    await Promise.all([loadOrders(), loadTodayStats()]);
  } catch (error) {
    setMessage(error.message);
  }
}

async function openOrderDetail(id) {
  try {
    const order = await api(`/api/orders/${id}`);
    state.currentOrder = order;
    renderOrderDetail(order);
    orderDetailModal.hidden = false;
  } catch (error) {
    alert(error.message);
  }
}

function closeOrderDetail() {
  orderDetailModal.hidden = true;
  state.currentOrder = null;
}

function renderOrderDetail(order) {
  const items = order.pricing.lines
    .map(
      (line) => `
        <div class="line">
          <span>${line.name} × ${line.quantity}${line.unit}</span>
          <strong>¥${money(line.amount)}</strong>
        </div>
      `
    )
    .join("");

  const statusLogs = order.statusLogs
    .map(
      (log) => `
        <div class="status-log-item">
          <span class="status-log-time">${timeText(log.createdAt)}</span>
          <span class="status-log-status badge">${log.status}</span>
          <span class="status-log-note">${log.note || "-"}</span>
        </div>
      `
    )
    .join("");

  let refundSection = "";
  if (order.refunds && order.refunds.length > 0) {
    const refundCards = order.refunds
      .map(
        (rf) => {
          const statusClass =
            rf.status === "待处理"
              ? "badge-refund-pending"
              : rf.status === "已确认"
              ? "badge-refund-confirmed"
              : "badge-refund-rejected";
          return `
            <div class="refund-detail-card">
              <div class="refund-detail-head">
                <span class="badge ${statusClass}">${rf.status}</span>
                <span class="order-id">${rf.id} · 申请于 ${timeText(rf.createdAt)}</span>
              </div>
              <div class="refund-detail-body">
                <div>退款金额：<strong class="refund-amount">¥${money(rf.amount)}</strong></div>
                <div>退款原因：${rf.reason}</div>
                ${rf.processedAt ? `<div>处理时间：${timeText(rf.processedAt)}</div>` : ""}
                ${rf.processNote ? `<div>处理备注：${rf.processNote}</div>` : ""}
              </div>
            </div>
          `;
        }
      )
      .join("");
    refundSection = `
      <div class="detail-section">
        <h3>退款记录</h3>
        <div class="refund-detail-list">${refundCards}</div>
      </div>
    `;
  } else {
    refundSection = `
      <div class="detail-section">
        <h3>退款记录</h3>
        <div class="empty-simple">暂无退款记录</div>
      </div>
    `;
  }

  const canRefund =
    order.status === "已完成" &&
    round2(order.remainingAmount) > 0 &&
    (!order.refunds || !order.refunds.some((r) => r.status === "待处理"));
  const refundBtn = canRefund
    ? `<button id="detailRefundBtn" class="primary" type="button">申请退款</button>`
    : "";

  orderDetailBody.innerHTML = `
    <div class="detail-section">
      <div class="detail-row">
        <div>
          <div class="detail-label">订单编号</div>
          <div class="detail-value"><strong>${order.id}</strong></div>
        </div>
        <div>
          <div class="detail-label">订单状态</div>
          <div class="detail-value"><span class="badge">${order.status}</span></div>
        </div>
      </div>
      <div class="detail-row">
        <div>
          <div class="detail-label">客户姓名</div>
          <div class="detail-value">${order.customerName}</div>
        </div>
        <div>
          <div class="detail-label">联系电话</div>
          <div class="detail-value">${order.phone}</div>
        </div>
      </div>
      <div class="detail-row">
        <div class="detail-wide">
          <div class="detail-label">收送地址</div>
          <div class="detail-value">${order.address}</div>
        </div>
      </div>
      <div class="detail-row">
        <div>
          <div class="detail-label">收送距离</div>
          <div class="detail-value">${order.distanceKm} 公里</div>
        </div>
        <div>
          <div class="detail-label">付款方式</div>
          <div class="detail-value">${order.paymentMethod}</div>
        </div>
        <div>
          <div class="detail-label">是否加急</div>
          <div class="detail-value">${order.rush ? "是" : "否"}</div>
        </div>
      </div>
    </div>

    <div class="detail-section">
      <h3>洗涤项目</h3>
      <div class="price-box">
        ${items}
        <div class="line"><span>收送费</span><strong>¥${money(order.pricing.pickupFee)}</strong></div>
        ${order.rush ? `<div class="line"><span>加急费</span><strong>¥${money(order.pricing.rushFee)}</strong></div>` : ""}
        <div class="line"><span>订单总额</span><strong>¥${money(order.pricing.totalAmount)}</strong></div>
        ${order.confirmedRefundAmount > 0 ? `<div class="line"><span>已确认退款</span><strong class="refund-amount">-¥${money(order.confirmedRefundAmount)}</strong></div>` : ""}
        <div class="price-total">
          <span>${order.confirmedRefundAmount > 0 ? "可退款余额" : "订单净额"}</span>
          <strong>¥${money(order.remainingAmount)}</strong>
        </div>
      </div>
    </div>

    <div class="detail-section">
      <h3>状态流转</h3>
      <div class="status-log-list">${statusLogs}</div>
    </div>

    ${refundSection}

    ${refundBtn}
  `;

  const detailRefundBtn = document.querySelector("#detailRefundBtn");
  if (detailRefundBtn) {
    detailRefundBtn.addEventListener("click", () => {
      closeOrderDetail();
      openRefundModal(order);
    });
  }
}

function openRefundModal(order) {
  rfOrderId.value = order.id;
  rfCustomer.value = order.customerName;
  const remaining = round2(order.remainingAmount);
  rfOrderAmount.value = `订单总额 ¥${money(order.pricing.totalAmount)}，可退款余额 ¥${money(remaining)}`;
  rfAmount.value = "";
  rfAmount.min = "0.01";
  rfAmount.max = String(remaining);
  rfAmount.step = "0.01";
  rfAmount.placeholder = `请输入 0.01 ~ ${money(remaining)}`;
  rfReason.value = "";
  setRefundMessage("");
  refundModal.hidden = false;
}

function closeRefundModal() {
  refundModal.hidden = true;
}

async function submitRefund(event) {
  event.preventDefault();
  setRefundMessage("");
  try {
    const maxAmount = round2(Number(rfAmount.max) || 0);
    const rawAmount = Number(rfAmount.value);
    const amount = round2(clamp(rawAmount, 0.01, maxAmount));
    if (amount <= 0) {
      throw new Error("退款金额必须大于 0");
    }
    if (amount > maxAmount) {
      throw new Error(`退款金额不能超过可退款余额 ¥${money(maxAmount)}`);
    }
    await api("/api/refunds", {
      method: "POST",
      body: JSON.stringify({
        orderId: rfOrderId.value,
        amount,
        reason: rfReason.value.trim(),
      }),
    });
    closeRefundModal();
    await Promise.all([loadOrders(), loadRefunds(), loadTodayStats()]);
  } catch (error) {
    setRefundMessage(error.message);
  }
}

async function processRefund(id, newStatus) {
  try {
    await api(`/api/refunds/${id}`, {
      method: "PATCH",
      body: JSON.stringify({ status: newStatus, note: `管理员${newStatus === "已确认" ? "确认退款" : "驳回退款"}` }),
    });
    await Promise.all([loadOrders(), loadRefunds(), loadTodayStats()]);
    if (state.currentOrder) {
      await openOrderDetail(state.currentOrder.id);
    }
  } catch (error) {
    alert(error.message);
  }
}

function renderOrders() {
  if (state.orders.length === 0) {
    ordersBox.innerHTML = `<div class="empty">暂无订单</div>`;
    return;
  }

  ordersBox.innerHTML = state.orders
    .map((order) => {
      const items = order.pricing.lines.map((line) => `${line.name} ${line.quantity}${line.unit}`).join("、");
      const actions = (nextStatus[order.status] || [])
        .map((status) => `<button class="status-btn ${status === "已取消" ? "cancel" : ""}" data-id="${order.id}" data-status="${status}" type="button">${status}</button>`)
        .join("");

      let refundBadge = "";
      if (order.refundStatus === "待处理") {
        refundBadge = `<span class="badge badge-refund-pending">退款中</span>`;
      } else if (order.refundStatus === "已确认" && order.confirmedRefundAmount > 0) {
        refundBadge = `<span class="badge badge-refund-confirmed">已退款 ¥${money(order.confirmedRefundAmount)}</span>`;
      } else if (order.refundStatus === "已驳回") {
        refundBadge = `<span class="badge badge-refund-rejected">退款驳回</span>`;
      }

      const refundBtn =
        order.status === "已完成" &&
        order.refundStatus !== "待处理" &&
        round2(order.remainingAmount) > 0
          ? `<button class="status-btn refund-btn" data-id="${order.id}" type="button">申请退款</button>`
          : "";

      return `
        <article class="order-card ${order.refundStatus === "待处理" ? "has-refund-pending" : ""}">
          <div class="order-head">
            <div>
              <strong>${order.customerName}</strong>
              <div class="order-id">${order.id} · ${timeText(order.createdAt)}</div>
            </div>
            <div class="badge-group">
              <span class="badge">${order.status}</span>
              ${refundBadge}
            </div>
          </div>
          <div class="order-main">
            <div>${order.phone} · ${order.address}</div>
            <div>${items}</div>
            <div>距离 ${order.distanceKm} 公里 · ${order.paymentMethod}${order.rush ? " · 加急" : ""}</div>
          </div>
          <div class="order-foot">
            <div class="actions">
              <button class="status-btn detail-btn" data-id="${order.id}" type="button">查看详情</button>
              ${actions}
              ${refundBtn}
            </div>
            <div class="money">¥${money(order.pricing.totalAmount)}</div>
          </div>
        </article>
      `;
    })
    .join("");

  ordersBox.querySelectorAll(".detail-btn").forEach((button) => {
    button.addEventListener("click", () => openOrderDetail(button.dataset.id));
  });

  ordersBox.querySelectorAll(".status-btn:not(.detail-btn):not(.refund-btn)").forEach((button) => {
    button.addEventListener("click", () => updateStatus(button.dataset.id, button.dataset.status));
  });

  ordersBox.querySelectorAll(".refund-btn").forEach((button) => {
    button.addEventListener("click", () => {
      const order = state.orders.find((o) => o.id === button.dataset.id);
      if (order) openRefundModal(order);
    });
  });
}

function renderRefundList() {
  if (state.refunds.length === 0) {
    refundList.innerHTML = `<div class="empty">暂无退款记录</div>`;
    return;
  }

  refundList.innerHTML = state.refunds
    .map((rf) => {
      const order = state.orders.find((o) => o.id === rf.orderId);
      const customerName = order ? order.customerName : rf.orderId;
      const orderAmount = order ? `¥${money(order.pricing.totalAmount)}` : "-";
      const statusClass =
        rf.status === "待处理"
          ? "badge-refund-pending"
          : rf.status === "已确认"
          ? "badge-refund-confirmed"
          : "badge-refund-rejected";

      const actions =
        rf.status === "待处理"
          ? `
            <button class="status-btn refund-approve" data-id="${rf.id}" type="button">确认退款</button>
            <button class="status-btn cancel refund-reject" data-id="${rf.id}" type="button">驳回</button>
          `
          : "";

      return `
        <div class="refund-card">
          <div class="refund-head">
            <div>
              <strong>${customerName}</strong>
              <div class="order-id">${rf.id} · 关联订单 ${rf.orderId} · ${timeText(rf.createdAt)}</div>
            </div>
            <span class="badge ${statusClass}">${rf.status}</span>
          </div>
          <div class="refund-main">
            <div>退款金额：<strong class="refund-amount">¥${money(rf.amount)}</strong>（原单 ${orderAmount}）</div>
            <div>退款原因：${rf.reason}</div>
            ${rf.processNote ? `<div>处理备注：${rf.processNote}</div>` : ""}
            ${rf.processedAt ? `<div class="order-id">处理时间：${timeText(rf.processedAt)}</div>` : ""}
          </div>
          <div class="refund-foot">
            <div class="actions">${actions}</div>
          </div>
        </div>
      `;
    })
    .join("");

  refundList.querySelectorAll(".refund-approve").forEach((button) => {
    button.addEventListener("click", () => processRefund(button.dataset.id, "已确认"));
  });
  refundList.querySelectorAll(".refund-reject").forEach((button) => {
    button.addEventListener("click", () => processRefund(button.dataset.id, "已驳回"));
  });
}

function setMessage(text, ok = false) {
  formMessage.textContent = text;
  formMessage.classList.toggle("ok", ok);
}

function setRefundMessage(text, ok = false) {
  refundMessage.textContent = text;
  refundMessage.classList.toggle("ok", ok);
}

function timeText(value) {
  return new Date(value).toLocaleString("zh-CN", { hour12: false });
}

boot().catch((error) => {
  ordersBox.innerHTML = `<div class="empty">${error.message}</div>`;
});
