const state = {
  rules: null,
  orders: [],
  filter: "",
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

const form = document.querySelector("#orderForm");
const itemList = document.querySelector("#itemList");
const priceLines = document.querySelector("#priceLines");
const totalAmount = document.querySelector("#totalAmount");
const formMessage = document.querySelector("#formMessage");
const ordersBox = document.querySelector("#orders");
const filters = document.querySelector("#filters");
const todayCount = document.querySelector("#todayCount");
const ruleText = document.querySelector("#ruleText");

async function boot() {
  state.rules = await api("/api/rules");
  renderRules();
  renderFilters();
  await loadOrders();
  form.addEventListener("input", renderPrice);
  form.addEventListener("submit", createOrder);
  document.querySelector("#resetBtn").addEventListener("click", () => {
    form.reset();
    renderPrice();
    setMessage("");
  });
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

async function loadOrders() {
  const suffix = state.filter ? `?status=${encodeURIComponent(state.filter)}` : "";
  state.orders = await api(`/api/orders${suffix}`);
  renderOrders();
}

function readForm() {
  const data = new FormData(form);
  const items = Array.from(itemList.querySelectorAll("input"))
    .map((input) => ({
      code: input.dataset.code,
      quantity: Number(input.value || 0),
    }))
    .filter((item) => item.quantity > 0);

  return {
    customerName: data.get("customerName").trim(),
    phone: data.get("phone").trim(),
    address: data.get("address").trim(),
    distanceKm: Number(data.get("distanceKm") || 0),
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
    const amount = rule.unitPrice * item.quantity;
    subtotal += amount;
    lines.push(`<div class="line"><span>${rule.name} x ${item.quantity}${rule.unit}</span><strong>¥${money(amount)}</strong></div>`);
  });
  const extraDistance = Math.max(0, req.distanceKm - state.rules.freeDistanceKm);
  const pickupFee = state.rules.basePickupFee + extraDistance * state.rules.extraKmFee;
  const rushFee = req.rush ? state.rules.rushFee : 0;
  const total = subtotal + pickupFee + rushFee;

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
    await api("/api/orders", {
      method: "POST",
      body: JSON.stringify(readForm()),
    });
    form.reset();
    itemList.querySelectorAll("input").forEach((input) => {
      input.value = "0";
    });
    renderPrice();
    setMessage("订单已创建", true);
    await loadOrders();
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
    await loadOrders();
  } catch (error) {
    setMessage(error.message);
  }
}

function renderOrders() {
  const today = new Date().toISOString().slice(0, 10);
  todayCount.textContent = state.orders.filter((order) => order.createdAt.slice(0, 10) === today).length;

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
      return `
        <article class="order-card">
          <div class="order-head">
            <div>
              <strong>${order.customerName}</strong>
              <div class="order-id">${order.id} · ${timeText(order.createdAt)}</div>
            </div>
            <span class="badge">${order.status}</span>
          </div>
          <div class="order-main">
            <div>${order.phone} · ${order.address}</div>
            <div>${items}</div>
            <div>距离 ${order.distanceKm} 公里 · ${order.paymentMethod}${order.rush ? " · 加急" : ""}</div>
          </div>
          <div class="order-foot">
            <div class="actions">${actions || "<span class='order-id'>无可执行状态</span>"}</div>
            <div class="money">¥${money(order.pricing.totalAmount)}</div>
          </div>
        </article>
      `;
    })
    .join("");

  ordersBox.querySelectorAll(".status-btn").forEach((button) => {
    button.addEventListener("click", () => updateStatus(button.dataset.id, button.dataset.status));
  });
}

function setMessage(text, ok = false) {
  formMessage.textContent = text;
  formMessage.classList.toggle("ok", ok);
}

function money(value) {
  return Number(value || 0).toFixed(2);
}

function timeText(value) {
  return new Date(value).toLocaleString("zh-CN", { hour12: false });
}

boot().catch((error) => {
  ordersBox.innerHTML = `<div class="empty">${error.message}</div>`;
});
