/* Contract-to-Cash Console — dependency-free SPA over the internal JSON API.
 * Hash routing: #/  #/account/{id}  #/contract/{id}  #/invoice/{id}
 *               #/invoices/{status}  #/views/renewals  #/views/trials
 */
"use strict";

const app = document.getElementById("app");
let meta = { features: {}, commands: {}, currencies: [] };

/* ---------- helpers ---------- */

async function api(path, postBody) {
  const opts = postBody !== undefined
    ? { method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify(postBody) }
    : undefined;
  const res = await fetch("api/v1" + path, opts);
  const body = await res.json().catch(() => ({}));
  if (!res.ok) {
    const message = body.error ? body.error.message : res.statusText;
    const err = new Error(message);
    err.code = body.error ? body.error.code : "http_" + res.status;
    err.status = res.status;
    throw err;
  }
  return body;
}

function el(tag, attrs = {}, ...children) {
  const node = document.createElement(tag);
  for (const [k, v] of Object.entries(attrs)) {
    if (k === "class") node.className = v;
    else if (k.startsWith("on")) node.addEventListener(k.slice(2), v);
    else node.setAttribute(k, v);
  }
  for (const child of children.flat()) {
    if (child == null) continue;
    node.append(child.nodeType ? child : document.createTextNode(child));
  }
  return node;
}

function money(m) {
  if (!m) return "—";
  const n = Number(m.amount);
  const text = Number.isFinite(n)
    ? n.toLocaleString(undefined, { maximumFractionDigits: 4 })
    : m.amount;
  return `${text} ${m.currency}`;
}

function when(iso) {
  if (!iso) return "—";
  const d = new Date(iso);
  return Number.isNaN(d.getTime()) || d.getTime() === 0 ? "—" : d.toLocaleString();
}

const BADGE_TONE = {
  active: "ok", paid: "ok", completed: "ok",
  trialing: "", draft: "", pending: "", finalized: "", issued: "",
  past_due: "warn", overdue: "warn", partial_paid: "warn", suspended: "warn",
  cancelled: "bad", expired: "bad", voided: "bad", failed: "bad",
  refunded: "warn", partially_refunded: "warn", charged_back: "bad",
};
function badge(status) {
  return el("span", { class: "badge " + (BADGE_TONE[status] || "") }, status);
}

function idLink(prefix, id) {
  return el("a", { class: "mono", href: `#/${prefix}/${id}` }, id);
}

function table(headers, rows) {
  return el("div", { class: "table-wrap" },
    el("table", {},
      el("thead", {}, el("tr", {}, headers.map((h) => el("th", {}, h)))),
      el("tbody", {}, rows.length
        ? rows
        : el("tr", {}, el("td", { colspan: String(headers.length), class: "muted" }, "No records")))));
}

function errorBanner(err) {
  return el("div", { class: "error-banner" }, err.message || String(err));
}

/* Paged section: renders rows for each page and a "Load more" button while
 * the API returns a next_cursor. */
function pagedTable(headers, fetchPage, rowFn) {
  const container = el("div");
  const body = el("tbody");
  const tableEl = el("table", {},
    el("thead", {}, el("tr", {}, headers.map((h) => el("th", {}, h)))),
    body);
  container.append(el("div", { class: "table-wrap" }, tableEl));
  const more = el("button", { class: "secondary load-more" }, "Load more");
  more.hidden = true;
  container.append(more);

  let cursor = "";
  async function load() {
    more.disabled = true;
    try {
      const page = await fetchPage(cursor);
      for (const item of page.items) body.append(rowFn(item));
      if (!page.items.length && !body.children.length) {
        body.append(el("tr", {}, el("td", { colspan: String(headers.length), class: "muted" }, "No records")));
      }
      cursor = page.next_cursor || "";
      more.hidden = !cursor;
    } catch (err) {
      container.prepend(errorBanner(err));
      more.hidden = true;
    } finally {
      more.disabled = false;
    }
  }
  more.addEventListener("click", load);
  load();
  return container;
}

function section(title, node) {
  return el("section", {}, el("h2", {}, title), node);
}

function kv(pairs) {
  const dl = el("dl", { class: "kv" });
  for (const [k, v] of pairs) {
    dl.append(el("dt", {}, k), el("dd", {}, v == null || v === "" ? "—" : v));
  }
  return dl;
}

/* Command card: buttons for host-enabled write operations. Each action may
 * require a reason; destructive ones ask for confirmation. On success the
 * current view is re-rendered. */
function commandCard(actions) {
  const status = el("div");
  const needsReason = actions.some((a) => a.needsReason);
  const reason = el("input", { type: "text", placeholder: "Reason" });

  const buttons = actions.map((a) => el("button", {
    class: a.danger ? "danger" : "secondary",
    onclick: async () => {
      const reasonText = reason.value.trim();
      if (a.needsReason && !reasonText) {
        status.replaceChildren(errorBanner(new Error(`"${a.label}" requires a reason.`)));
        return;
      }
      if (a.confirm && !window.confirm(a.confirm)) return;
      status.replaceChildren();
      try {
        await api(a.path, a.body ? a.body(reasonText) : {});
        route(); // reload the current view to show the new state
      } catch (err) {
        status.replaceChildren(errorBanner(err));
      }
    },
  }, a.label));

  const row = el("div", { class: "action-row" });
  if (needsReason) row.append(reason);
  row.append(...buttons);
  return el("div", { class: "card" }, status, row);
}

/* Grant-credit form for the account view (shown when the host provided
 * balance commands). */
function grantCreditForm(accountID) {
  const status = el("div");
  const amount = el("input", { type: "text", inputmode: "decimal", placeholder: "Amount" });
  const currency = el("select", {},
    (meta.currencies.length ? meta.currencies : ["JPY"]).map((c) => el("option", { value: c }, c)));
  const description = el("input", { type: "text", placeholder: "Description (e.g. goodwill)" });
  const submit = el("button", { class: "secondary", onclick: async () => {
    status.replaceChildren();
    try {
      await api(`/accounts/${encodeURIComponent(accountID)}/credits`, {
        amount: amount.value.trim(),
        currency: currency.value,
        description: description.value.trim(),
      });
      route();
    } catch (err) {
      status.replaceChildren(errorBanner(err));
    }
  } }, "Grant credit");
  return el("div", { class: "card" }, status,
    el("div", { class: "action-row" }, amount, currency, description, submit));
}

/* ---------- row renderers ---------- */

function contractRow(c) {
  return el("tr", {},
    el("td", {}, idLink("contract", c.id)),
    el("td", {}, badge(c.status)),
    el("td", {}, c.contract_type),
    el("td", { class: "num" }, money(c.price)),
    el("td", {}, c.interval),
    el("td", {}, c.current_period ? `${when(c.current_period.start)} → ${when(c.current_period.end)}` : "—"),
    el("td", {}, c.auto_renew ? "auto-renew" : ""));
}
const CONTRACT_HEADERS = ["Contract", "Status", "Type", "Price", "Interval", "Current period", ""];

function invoiceRow(inv) {
  return el("tr", {},
    el("td", {}, idLink("invoice", inv.id)),
    el("td", {}, badge(inv.status)),
    el("td", { class: "num" }, money(inv.total)),
    el("td", { class: "num" }, money(inv.amount_due)),
    el("td", {}, when(inv.issue_date)),
    el("td", {}, when(inv.due_date)),
    el("td", {}, idLink("account", inv.account_id)));
}
const INVOICE_HEADERS = ["Invoice", "Status", "Total", "Due", "Issued", "Due date", "Account"];

function paymentRow(p) {
  return el("tr", {},
    el("td", { class: "mono" }, p.id),
    el("td", {}, badge(p.status)),
    el("td", { class: "num" }, money(p.amount)),
    el("td", {}, p.method),
    el("td", {}, when(p.processed_at)),
    el("td", {}, idLink("invoice", p.invoice_id)));
}
const PAYMENT_HEADERS = ["Payment", "Status", "Amount", "Method", "Processed", "Invoice"];

/* ---------- views ---------- */

function viewHome() {
  const input = el("input", {
    type: "search",
    placeholder: meta.features.customers
      ? "Search customers by name or email — or paste an account ID"
      : "Paste an account ID (no customer directory configured)",
  });
  const results = el("div");

  async function search() {
    const q = input.value.trim();
    if (!q) return;
    results.replaceChildren();
    if (!meta.features.customers) {
      location.hash = `#/account/${encodeURIComponent(q)}`;
      return;
    }
    try {
      const page = await api(`/customers?q=${encodeURIComponent(q)}`);
      results.append(table(["Customer", "Email", "Account"],
        page.items.map((c) => el("tr", {},
          el("td", {}, c.name || "—"),
          el("td", {}, c.email || "—"),
          el("td", {}, idLink("account", c.account_id))))));
      results.append(el("p", { class: "muted" },
        "Not found? You can also open an account directly: ",
        el("a", { href: `#/account/${encodeURIComponent(q)}` }, "open as account ID")));
    } catch (err) {
      results.append(errorBanner(err));
    }
  }

  input.addEventListener("keydown", (e) => { if (e.key === "Enter") search(); });
  app.replaceChildren(
    el("h1", {}, "Customer search"),
    el("div", { class: "searchbox" }, input, el("button", { onclick: search }, "Search")),
    results,
    el("p", { class: "muted" },
      "Operational views: ",
      el("a", { href: "#/invoices/overdue" }, "overdue invoices"), " · ",
      el("a", { href: "#/views/renewals" }, "contracts due for renewal"), " · ",
      el("a", { href: "#/views/trials" }, "trials ending soon")));
  input.focus();
}

async function viewAccount(id) {
  app.replaceChildren(el("h1", {}, "Account"), el("p", { class: "muted" }, "Loading…"));
  let profile = { account_id: id };
  try {
    profile = await api(`/accounts/${encodeURIComponent(id)}`);
  } catch (err) {
    app.replaceChildren(el("h1", {}, "Account"), errorBanner(err));
    return;
  }
  const c = profile.customer;
  const header = el("div", { class: "card" }, kv([
    ["Name", c ? c.name : null],
    ["Email", c ? c.email : null],
    ["Account ID", el("span", { class: "mono" }, profile.account_id)],
  ]));

  const nodes = [
    el("h1", {}, c && c.name ? c.name : "Account"),
    header,
    section("Contracts", pagedTable(CONTRACT_HEADERS,
      (cur) => api(`/accounts/${encodeURIComponent(id)}/contracts?cursor=${encodeURIComponent(cur)}`),
      contractRow)),
    section("Invoices", pagedTable(INVOICE_HEADERS,
      (cur) => api(`/accounts/${encodeURIComponent(id)}/invoices?cursor=${encodeURIComponent(cur)}`),
      invoiceRow)),
    section("Payments", pagedTable(PAYMENT_HEADERS,
      (cur) => api(`/accounts/${encodeURIComponent(id)}/payments?cursor=${encodeURIComponent(cur)}`),
      paymentRow)),
  ];

  if (meta.features.balances) {
    const balances = el("div", {}, el("p", { class: "muted" }, "Loading…"));
    api(`/accounts/${encodeURIComponent(id)}/balances`).then((page) => {
      balances.replaceChildren(...page.items
        .filter((b) => b.entries.length || Number(b.available.amount) !== 0)
        .map((b) => el("div", { class: "card" },
          el("strong", {}, `Available: ${money(b.available)}`),
          b.entries.length
            ? table(["Entry", "Original", "Remaining", "Reason", "Expires", ""],
              b.entries.map((e) => el("tr", {},
                el("td", { class: "mono" }, e.id),
                el("td", { class: "num" }, money(e.original_amount)),
                el("td", { class: "num" }, money(e.remaining_amount)),
                el("td", {}, e.reason),
                el("td", {}, e.expires_at ? when(e.expires_at) : "—"),
                el("td", {}, e.expired ? badge("expired") : (e.fully_consumed ? badge("consumed") : "")))))
            : el("p", { class: "muted" }, "No ledger entries"))));
      if (!balances.children.length) {
        balances.replaceChildren(el("p", { class: "muted" }, "No credit balance"));
      }
    }).catch((err) => balances.replaceChildren(errorBanner(err)));
    const balanceSection = el("div", {}, balances);
    if (meta.commands && meta.commands.balances) {
      balanceSection.append(grantCreditForm(id));
    }
    nodes.push(section("Credit balance", balanceSection));
  }

  app.replaceChildren(...nodes);
}

async function viewContract(id) {
  app.replaceChildren(el("h1", {}, "Contract"), el("p", { class: "muted" }, "Loading…"));
  let d;
  try {
    d = await api(`/contracts/${encodeURIComponent(id)}`);
  } catch (err) {
    app.replaceChildren(el("h1", {}, "Contract"), errorBanner(err));
    return;
  }

  const detailCard = el("div", { class: "card" }, kv([
    ["Status", badge(d.status)],
    ["Type", d.contract_type],
    ["Account", idLink("account", d.account_id)],
    ["Price", money(d.price) + (d.interval ? ` / ${d.interval}` : "")],
    ["Price ID", el("span", { class: "mono" }, d.price_id)],
    ["Current period", d.current_period ? `${when(d.current_period.start)} → ${when(d.current_period.end)}` : null],
    ["Auto renew", d.auto_renew ? "yes" : "no"],
    ["Cancel at period end", d.cancel_at_period_end ? "yes" : "no"],
    ["Trial ends", d.trial_end_date ? when(d.trial_end_date) : null],
    ["Suspended at", d.suspended_at ? `${when(d.suspended_at)} (${d.suspension_reason || "no reason"})` : null],
    ["Pending price change", d.pending_price_id ? el("span", { class: "mono" }, d.pending_price_id) : null],
    ["Version", String(d.version)],
  ]));

  const nodes = [
    el("h1", {}, "Contract ", el("span", { class: "mono" }, d.id)),
    detailCard,
    section("Invoices", pagedTable(INVOICE_HEADERS,
      (cur) => api(`/contracts/${encodeURIComponent(id)}/invoices?cursor=${encodeURIComponent(cur)}`),
      invoiceRow)),
  ];

  if (meta.features.timeline) {
    const list = el("ul", { class: "timeline" }, el("li", { class: "muted" }, "Loading…"));
    api(`/contracts/${encodeURIComponent(id)}/timeline`).then((page) => {
      list.replaceChildren(...page.items.map((e) => el("li", {},
        el("div", {}, el("strong", {}, e.event_type), " ",
          el("span", { class: "muted" }, e.user_id ? `by ${e.user_id}` : "")),
        el("div", { class: "when" }, when(e.occurred_at)),
        el("details", {}, el("summary", { class: "muted" }, "payload"),
          el("pre", {}, JSON.stringify(e.data, null, 2))))));
      if (!page.items.length) list.replaceChildren(el("li", { class: "muted" }, "No events"));
    }).catch((err) => list.replaceChildren(el("li", {}, errorBanner(err))));
    nodes.splice(2, 0, section("Timeline", list));
  }

  // Actions go right under the detail card, above the timeline.
  if (meta.commands && meta.commands.contracts) {
    const base = `/contracts/${encodeURIComponent(id)}`;
    const actions = [];
    if (["active", "past_due"].includes(d.status)) {
      actions.push({ label: "Suspend", needsReason: true,
        path: base + "/suspend", body: (reason) => ({ reason }) });
    }
    if (d.status === "suspended") {
      actions.push({ label: "Resume", path: base + "/resume" });
    }
    if (!["cancelled", "expired"].includes(d.status)) {
      actions.push({ label: "Cancel contract", danger: true, needsReason: true,
        confirm: "Cancel this contract? This cannot be undone.",
        path: base + "/cancel", body: (reason) => ({ reason }) });
    }
    if (actions.length) nodes.splice(2, 0, section("Actions", commandCard(actions)));
  }

  app.replaceChildren(...nodes);
}

async function viewInvoice(id) {
  app.replaceChildren(el("h1", {}, "Invoice"), el("p", { class: "muted" }, "Loading…"));
  let d;
  try {
    d = await api(`/invoices/${encodeURIComponent(id)}`);
  } catch (err) {
    app.replaceChildren(el("h1", {}, "Invoice"), errorBanner(err));
    return;
  }

  const breakdown = el("div", { class: "card" }, kv([
    ["Status", badge(d.status)],
    ["Number", d.invoice_number],
    ["Account", idLink("account", d.account_id)],
    ["Contract", idLink("contract", d.contract_id)],
    ["Billing period", d.billing_period ? `${when(d.billing_period.start)} → ${when(d.billing_period.end)}` : null],
    ["Subtotal", money(d.subtotal)],
    ["Discount", "− " + money(d.discount_amount)],
    ["Tax", "+ " + money(d.tax_amount)],
    ["Total", money(d.total)],
    ["Credit applied", "− " + money(d.applied_balance)],
    ["Amount due", money(d.amount_due)],
    ["Paid", money(d.paid_amount) + (d.paid_at ? ` (${when(d.paid_at)})` : "")],
    ["Balance", money(d.balance)],
    ["Issued", when(d.issue_date)],
    ["Due date", when(d.due_date)],
    ["Revision of", d.revision_of ? idLink("invoice", d.revision_of) : null],
    ["Original invoice", d.original_invoice_id ? idLink("invoice", d.original_invoice_id) : null],
    ["Void reason", d.void_reason],
  ]));

  const nodes = [el("h1", {}, "Invoice ", el("span", { class: "mono" }, d.id)), breakdown];

  if (meta.commands && meta.commands.invoices) {
    const base = `/invoices/${encodeURIComponent(id)}`;
    const actions = [];
    if (d.status === "draft") {
      actions.push({ label: "Finalize", path: base + "/finalize",
        confirm: "Finalize this invoice? It becomes immutable." });
    }
    if (!["voided", "paid", "refunded"].includes(d.status)) {
      actions.push({ label: "Void invoice", danger: true, needsReason: true,
        confirm: "Void this invoice?",
        path: base + "/void", body: (reason) => ({ reason }) });
    }
    if (actions.length) nodes.push(section("Actions", commandCard(actions)));
  }

  if (d.line_items && d.line_items.length) {
    nodes.push(section("Line items", table(["Description", "Qty", "Unit price", "Amount"],
      d.line_items.map((li) => el("tr", {},
        el("td", {}, li.description),
        el("td", { class: "num" }, String(li.quantity)),
        el("td", { class: "num" }, money(li.unit_price)),
        el("td", { class: "num" }, money(li.amount)))))));
  }

  const payments = el("div", {}, el("p", { class: "muted" }, "Loading…"));
  api(`/invoices/${encodeURIComponent(id)}/payments`).then((page) => {
    payments.replaceChildren(table(PAYMENT_HEADERS, page.items.map(paymentRow)));
  }).catch((err) => payments.replaceChildren(errorBanner(err)));
  nodes.push(section("Payments", payments));

  app.replaceChildren(...nodes);
}

function viewInvoicesByStatus(status) {
  app.replaceChildren(
    el("h1", {}, status === "overdue" ? "Overdue invoices" : `Invoices — ${status}`),
    pagedTable(INVOICE_HEADERS,
      (cur) => api(`/invoices?status=${encodeURIComponent(status)}&cursor=${encodeURIComponent(cur)}`),
      invoiceRow));
}

async function viewContractList(title, path) {
  app.replaceChildren(el("h1", {}, title), el("p", { class: "muted" }, "Loading…"));
  try {
    const page = await api(path);
    app.replaceChildren(el("h1", {}, title),
      table(CONTRACT_HEADERS, page.items.map(contractRow)));
  } catch (err) {
    app.replaceChildren(el("h1", {}, title), errorBanner(err));
  }
}

/* ---------- router ---------- */

function route() {
  const hash = location.hash.replace(/^#\/?/, "");
  const [head, ...rest] = hash.split("/");
  const arg = decodeURIComponent(rest.join("/"));
  switch (head) {
    case "account": return viewAccount(arg);
    case "contract": return viewContract(arg);
    case "invoice": return viewInvoice(arg);
    case "invoices": return viewInvoicesByStatus(arg || "overdue");
    case "views":
      if (arg === "renewals") return viewContractList("Contracts due for renewal", "/views/renewals");
      if (arg === "trials") return viewContractList("Trials ending soon", "/views/trials-ending");
      return viewHome();
    default: return viewHome();
  }
}

async function showWhoami() {
  if (!meta.features.identity) return;
  try {
    const me = await api("/me");
    if (me.identity) {
      const label = me.identity.name || me.identity.email || me.identity.user_id;
      const chip = document.getElementById("whoami");
      chip.textContent = `👤 ${label}`;
      chip.hidden = false;
    }
  } catch { /* non-fatal: the chip just stays hidden */ }
}

window.addEventListener("hashchange", route);

api("/meta")
  .then((m) => { meta = m; route(); showWhoami(); })
  .catch((err) => {
    const hint = err.status === 401
      ? "You are not signed in. Sign in through your organization's SSO and reload."
      : err.status === 403
        ? "Your account is not allowed to use this console."
        : "";
    const nodes = [errorBanner(err)];
    if (hint) nodes.push(el("p", { class: "muted" }, hint));
    app.replaceChildren(...nodes);
  });
