"use client";

import { FormEvent, KeyboardEvent, useCallback, useEffect, useMemo, useState } from "react";

import {
  createCustomer,
  createProduct,
  createPurchase,
  createSale,
  createStockMovement,
  createSupplier,
  Customer,
  getCapabilities,
  listCustomers,
  listProducts,
  listPurchases,
  listSales,
  listStockMovements,
  listSuppliers,
  Product,
  Purchase,
  Sale,
  StockMovement,
  Supplier,
  TenantContextResponse,
  updateCapabilities,
  updateCustomer,
  updateProduct,
  updateSupplier,
} from "@/lib/api-client";
import { downloadCsvFile } from "@/lib/csv-export";

interface CommerceSectionProps {
  tenant: TenantContextResponse;
}

type CommerceTab = "catalog" | "parties" | "purchases" | "inventory";

const COMMERCE_TABS: Array<{ id: CommerceTab; label: string }> = [
  { id: "catalog", label: "Catalog & Sales" },
  { id: "parties", label: "Customers & Suppliers" },
  { id: "purchases", label: "Purchases" },
  { id: "inventory", label: "Inventory & Capabilities" },
];

export function CommerceSection({ tenant }: CommerceSectionProps) {
  const canWrite = tenant.permissions.includes("commerce:write");
  const canManage = tenant.permissions.includes("tenant:manage");

  const [subTab, setSubTab] = useState<CommerceTab>("catalog");
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState<string | null>(null);
  const [feedback, setFeedback] = useState<{ kind: "success" | "error"; text: string } | null>(null);

  const [products, setProducts] = useState<Product[]>([]);
  const [sales, setSales] = useState<Sale[]>([]);
  const [customers, setCustomers] = useState<Customer[]>([]);
  const [suppliers, setSuppliers] = useState<Supplier[]>([]);
  const [purchases, setPurchases] = useState<Purchase[]>([]);
  const [stockMovements, setStockMovements] = useState<StockMovement[]>([]);
  const [inventoryEnabled, setInventoryEnabled] = useState<boolean | null>(null);

  // Product form
  const [prodName, setProdName] = useState("");
  const [prodKind, setProdKind] = useState<"product" | "service">("product");
  const [prodCategory, setProdCategory] = useState("General");
  const [prodSku, setProdSku] = useState("");
  const [prodUnit, setProdUnit] = useState("pcs");
  const [prodPrice, setProdPrice] = useState("");
  const [savingProd, setSavingProd] = useState(false);

  // Sale form
  const [saleProductId, setSaleProductId] = useState("");
  const [saleQty, setSaleQty] = useState("1");
  const [saleUnitPrice, setSaleUnitPrice] = useState("");
  const [savingSale, setSavingSale] = useState(false);

  // Customer & Supplier forms
  const [custName, setCustName] = useState("");
  const [custContact, setCustContact] = useState("");
  const [supName, setSupName] = useState("");
  const [supContact, setSupContact] = useState("");

  // Purchase form
  const [purchSupplierId, setPurchSupplierId] = useState("");
  const [purchProductId, setPurchProductId] = useState("");
  const [purchQty, setPurchQty] = useState("1");
  const [purchUnitCost, setPurchUnitCost] = useState("");
  const [savingPurch, setSavingPurch] = useState(false);

  // Stock movement form
  const [mvProductId, setMvProductId] = useState("");
  const [mvType, setMvType] = useState<"in" | "out" | "adjustment">("in");
  const [mvQtyDelta, setMvQtyDelta] = useState("1");
  const [mvRef, setMvRef] = useState("");
  const [savingMv, setSavingMv] = useState(false);
  const [togglingCap, setTogglingCap] = useState(false);

  // Catalog search & pagination
  const [prodSearch, setProdSearch] = useState("");
  const [prodStatusFilter, setProdStatusFilter] = useState<"all" | "active" | "archived">("all");
  const [prodPage, setProdPage] = useState(1);
  const PAGE_SIZE = 8;

  // Inline edit state for products, customers, and suppliers
  const [editingProd, setEditingProd] = useState<{
    id: string;
    name: string;
    category: string;
    sku: string;
    unit_of_measure: string;
    default_price: string;
  } | null>(null);
  const [savingEditProd, setSavingEditProd] = useState(false);

  const [editingCust, setEditingCust] = useState<{
    id: string;
    display_name: string;
    contact_info: string;
  } | null>(null);
  const [savingEditCust, setSavingEditCust] = useState(false);

  const [editingSup, setEditingSup] = useState<{
    id: string;
    display_name: string;
    contact_info: string;
  } | null>(null);
  const [savingEditSup, setSavingEditSup] = useState(false);

  const loadData = useCallback(async () => {
    setLoading(true);
    setError(null);
    const [pRes, sRes, cRes, supRes, purRes, capRes] = await Promise.all([
      listProducts(tenant.tenant_id),
      listSales(tenant.tenant_id),
      listCustomers(tenant.tenant_id),
      listSuppliers(tenant.tenant_id),
      listPurchases(tenant.tenant_id),
      getCapabilities(tenant.tenant_id),
    ]);

    if (!pRes.ok || !sRes.ok) {
      const errObj = !pRes.ok ? pRes.error : !sRes.ok ? sRes.error : null;
      setError(errObj ? `${errObj.code}: ${errObj.message}` : "Failed to load commerce data.");
      setLoading(false);
      return;
    }

    setProducts(pRes.data.items);
    setSales(sRes.data.items);
    setCustomers(cRes.ok ? cRes.data.items : []);
    setSuppliers(supRes.ok ? supRes.data.items : []);
    setPurchases(purRes.ok ? purRes.data.items : []);

    const invOn = capRes.ok ? capRes.data.inventory : false;
    setInventoryEnabled(invOn);
    if (invOn) {
      const mvRes = await listStockMovements(tenant.tenant_id);
      if (mvRes.ok) {
        setStockMovements(mvRes.data.items);
      } else {
        setStockMovements([]);
      }
    } else {
      setStockMovements([]);
    }

    if (pRes.data.items.length > 0) {
      if (!saleProductId) {
        setSaleProductId(pRes.data.items[0].id);
        setSaleUnitPrice(pRes.data.items[0].default_price);
      }
      if (!purchProductId) {
        setPurchProductId(pRes.data.items[0].id);
        setPurchUnitCost(pRes.data.items[0].default_price);
      }
      if (!mvProductId) {
        setMvProductId(pRes.data.items[0].id);
      }
    }
    setLoading(false);
  }, [tenant.tenant_id, saleProductId, purchProductId, mvProductId]);

  useEffect(() => {
    let cancelled = false;
    void Promise.resolve().then(() => {
      if (!cancelled) void loadData();
    });
    return () => {
      cancelled = true;
    };
  }, [loadData]);

  function handleSubTabKeyDown(event: KeyboardEvent<HTMLDivElement>) {
    const idx = COMMERCE_TABS.findIndex((t) => t.id === subTab);
    let nextId: CommerceTab | null = null;
    if (event.key === "ArrowRight") {
      event.preventDefault();
      nextId = COMMERCE_TABS[(idx + 1) % COMMERCE_TABS.length].id;
    } else if (event.key === "ArrowLeft") {
      event.preventDefault();
      nextId = COMMERCE_TABS[(idx - 1 + COMMERCE_TABS.length) % COMMERCE_TABS.length].id;
    } else if (event.key === "Home") {
      event.preventDefault();
      nextId = COMMERCE_TABS[0].id;
    } else if (event.key === "End") {
      event.preventDefault();
      nextId = COMMERCE_TABS[COMMERCE_TABS.length - 1].id;
    }
    if (nextId) {
      setSubTab(nextId);
      document.getElementById(`commerce-tab-${nextId}`)?.focus();
    }
  }

  async function handleCreateProduct(e: FormEvent<HTMLFormElement>) {
    e.preventDefault();
    setFeedback(null);
    if (!prodName.trim() || !prodPrice.trim()) {
      setFeedback({ kind: "error", text: "Product name and default price are required." });
      return;
    }
    setSavingProd(true);
    const res = await createProduct(tenant.tenant_id, {
      name: prodName.trim(),
      kind: prodKind,
      category: prodCategory.trim() || "General",
      sku: prodSku.trim(),
      unit_of_measure: prodUnit.trim() || "pcs",
      default_price: prodPrice.trim(),
    });
    setSavingProd(false);
    if (!res.ok) {
      setFeedback({ kind: "error", text: `${res.error.code}: ${res.error.message}` });
      return;
    }
    setProdName("");
    setProdSku("");
    setProdPrice("");
    setFeedback({ kind: "success", text: `Saved catalog item "${res.data.name}".` });
    await loadData();
  }

  async function handleCreateSale(e: FormEvent<HTMLFormElement>) {
    e.preventDefault();
    setFeedback(null);
    const chosen = products.find((p) => p.id === saleProductId);
    if (!chosen || !saleQty.trim() || !saleUnitPrice.trim()) {
      setFeedback({ kind: "error", text: "Select a product and provide quantity and unit price." });
      return;
    }
    setSavingSale(true);
    const res = await createSale(tenant.tenant_id, {
      status: "completed",
      source_type: "manual",
      items: [
        {
          product_id: chosen.id,
          quantity: saleQty.trim(),
          unit_price: saleUnitPrice.trim(),
          discount: "0",
        },
      ],
    });
    setSavingSale(false);
    if (!res.ok) {
      setFeedback({ kind: "error", text: `${res.error.code}: ${res.error.message}` });
      return;
    }
    setFeedback({ kind: "success", text: `Recorded sale (${tenant.currency} ${res.data.total_amount}).` });
    await loadData();
  }

  async function handleCreateCustomer(e: FormEvent<HTMLFormElement>) {
    e.preventDefault();
    setFeedback(null);
    if (!custName.trim()) {
      setFeedback({ kind: "error", text: "Customer display name is required." });
      return;
    }
    const res = await createCustomer(tenant.tenant_id, {
      display_name: custName.trim(),
      contact_info: custContact.trim(),
    });
    if (!res.ok) {
      setFeedback({ kind: "error", text: `${res.error.code}: ${res.error.message}` });
      return;
    }
    setCustName("");
    setCustContact("");
    setFeedback({ kind: "success", text: `Added customer "${res.data.display_name}".` });
    await loadData();
  }

  async function handleCreateSupplier(e: FormEvent<HTMLFormElement>) {
    e.preventDefault();
    setFeedback(null);
    if (!supName.trim()) {
      setFeedback({ kind: "error", text: "Supplier display name is required." });
      return;
    }
    const res = await createSupplier(tenant.tenant_id, {
      display_name: supName.trim(),
      contact_info: supContact.trim(),
    });
    if (!res.ok) {
      setFeedback({ kind: "error", text: `${res.error.code}: ${res.error.message}` });
      return;
    }
    setSupName("");
    setSupContact("");
    setFeedback({ kind: "success", text: `Added supplier "${res.data.display_name}".` });
    await loadData();
  }

  async function handleCreatePurchase(e: FormEvent<HTMLFormElement>) {
    e.preventDefault();
    setFeedback(null);
    if (!purchProductId || !purchQty.trim() || !purchUnitCost.trim()) {
      setFeedback({ kind: "error", text: "Select a product and provide quantity and unit cost." });
      return;
    }
    setSavingPurch(true);
    const res = await createPurchase(tenant.tenant_id, {
      supplier_id: purchSupplierId || null,
      status: "completed",
      source_type: "manual",
      items: [
        {
          product_id: purchProductId,
          quantity: purchQty.trim(),
          unit_cost: purchUnitCost.trim(),
        },
      ],
    });
    setSavingPurch(false);
    if (!res.ok) {
      setFeedback({ kind: "error", text: `${res.error.code}: ${res.error.message}` });
      return;
    }
    setFeedback({ kind: "success", text: `Recorded purchase (${tenant.currency} ${res.data.total_amount}).` });
    await loadData();
  }

  async function handleToggleInventory(nextEnabled: boolean) {
    setFeedback(null);
    setTogglingCap(true);
    const res = await updateCapabilities(tenant.tenant_id, { inventory: nextEnabled });
    setTogglingCap(false);
    if (!res.ok) {
      setFeedback({ kind: "error", text: `${res.error.code}: ${res.error.message}` });
      return;
    }
    setFeedback({
      kind: "success",
      text: nextEnabled
        ? "Inventory capability enabled for this tenant."
        : "Inventory capability disabled for this tenant.",
    });
    await loadData();
  }

  async function handleCreateStockMovement(e: FormEvent<HTMLFormElement>) {
    e.preventDefault();
    setFeedback(null);
    if (!mvProductId || !mvQtyDelta.trim()) {
      setFeedback({ kind: "error", text: "Product and quantity delta are required." });
      return;
    }
    setSavingMv(true);
    const res = await createStockMovement(tenant.tenant_id, {
      product_id: mvProductId,
      movement_type: mvType,
      quantity_delta: mvQtyDelta.trim(),
      source_type: "manual",
      reference_id: mvRef.trim(),
    });
    setSavingMv(false);
    if (!res.ok) {
      setFeedback({ kind: "error", text: `${res.error.code}: ${res.error.message}` });
      return;
    }
    setMvRef("");
    setFeedback({ kind: "success", text: `Recorded stock movement (${res.data.movement_type}: ${res.data.quantity_delta}).` });
    await loadData();
  }

  async function handleToggleProductStatus(p: Product) {
    setFeedback(null);
    const nextStatus: "active" | "archived" = p.status === "archived" ? "active" : "archived";
    const res = await updateProduct(tenant.tenant_id, p.id, { status: nextStatus });
    if (!res.ok) {
      setFeedback({ kind: "error", text: `${res.error.code}: ${res.error.message}` });
      return;
    }
    setFeedback({ kind: "success", text: `Updated "${p.name}" to ${nextStatus}.` });
    await loadData();
  }

  async function handleToggleCustomerStatus(c: Customer) {
    setFeedback(null);
    const nextStatus: "active" | "archived" = c.status === "archived" ? "active" : "archived";
    const res = await updateCustomer(tenant.tenant_id, c.id, { status: nextStatus });
    if (!res.ok) {
      setFeedback({ kind: "error", text: `${res.error.code}: ${res.error.message}` });
      return;
    }
    setFeedback({ kind: "success", text: `Updated customer "${c.display_name}" to ${nextStatus}.` });
    await loadData();
  }

  async function handleToggleSupplierStatus(s: Supplier) {
    setFeedback(null);
    const nextStatus: "active" | "archived" = s.status === "archived" ? "active" : "archived";
    const res = await updateSupplier(tenant.tenant_id, s.id, { status: nextStatus });
    if (!res.ok) {
      setFeedback({ kind: "error", text: `${res.error.code}: ${res.error.message}` });
      return;
    }
    setFeedback({ kind: "success", text: `Updated supplier "${s.display_name}" to ${nextStatus}.` });
    await loadData();
  }

  async function handleSaveEditProduct(e: FormEvent<HTMLFormElement>) {
    e.preventDefault();
    if (!editingProd) return;
    setFeedback(null);
    if (!editingProd.name.trim() || !editingProd.default_price.trim()) {
      setFeedback({ kind: "error", text: "Product name and default price are required." });
      return;
    }
    setSavingEditProd(true);
    const res = await updateProduct(tenant.tenant_id, editingProd.id, {
      name: editingProd.name.trim(),
      category: editingProd.category.trim(),
      sku: editingProd.sku.trim(),
      unit_of_measure: editingProd.unit_of_measure.trim() || "pcs",
      default_price: editingProd.default_price.trim(),
    });
    setSavingEditProd(false);
    if (!res.ok) {
      setFeedback({ kind: "error", text: `${res.error.code}: ${res.error.message}` });
      return;
    }
    setEditingProd(null);
    setFeedback({ kind: "success", text: `Saved changes to "${res.data.name}".` });
    await loadData();
  }

  async function handleSaveEditCustomer(e: FormEvent<HTMLFormElement>) {
    e.preventDefault();
    if (!editingCust) return;
    setFeedback(null);
    if (!editingCust.display_name.trim()) {
      setFeedback({ kind: "error", text: "Customer name cannot be empty." });
      return;
    }
    setSavingEditCust(true);
    const res = await updateCustomer(tenant.tenant_id, editingCust.id, {
      display_name: editingCust.display_name.trim(),
      contact_info: editingCust.contact_info.trim(),
    });
    setSavingEditCust(false);
    if (!res.ok) {
      setFeedback({ kind: "error", text: `${res.error.code}: ${res.error.message}` });
      return;
    }
    setEditingCust(null);
    setFeedback({ kind: "success", text: `Saved changes to customer "${res.data.display_name}".` });
    await loadData();
  }

  async function handleSaveEditSupplier(e: FormEvent<HTMLFormElement>) {
    e.preventDefault();
    if (!editingSup) return;
    setFeedback(null);
    if (!editingSup.display_name.trim()) {
      setFeedback({ kind: "error", text: "Supplier name cannot be empty." });
      return;
    }
    setSavingEditSup(true);
    const res = await updateSupplier(tenant.tenant_id, editingSup.id, {
      display_name: editingSup.display_name.trim(),
      contact_info: editingSup.contact_info.trim(),
    });
    setSavingEditSup(false);
    if (!res.ok) {
      setFeedback({ kind: "error", text: `${res.error.code}: ${res.error.message}` });
      return;
    }
    setEditingSup(null);
    setFeedback({ kind: "success", text: `Saved changes to supplier "${res.data.display_name}".` });
    await loadData();
  }

  const filteredProducts = useMemo(() => {
    const q = prodSearch.trim().toLowerCase();
    return products.filter((p) => {
      if (prodStatusFilter !== "all" && p.status !== prodStatusFilter) return false;
      if (!q) return true;
      return (
        p.name.toLowerCase().includes(q) ||
        (p.sku ?? "").toLowerCase().includes(q) ||
        p.category.toLowerCase().includes(q)
      );
    });
  }, [products, prodSearch, prodStatusFilter]);

  const totalProdPages = Math.max(1, Math.ceil(filteredProducts.length / PAGE_SIZE));
  const safeProdPage = Math.min(prodPage, totalProdPages);
  const pagedProducts = filteredProducts.slice((safeProdPage - 1) * PAGE_SIZE, safeProdPage * PAGE_SIZE);

  const productNameById = new Map(products.map((p) => [p.id, p.name]));

  return (
    <section aria-labelledby="commerce-heading" className="main-grid">
      <div className="card-header cascade-reveal reveal-0">
        <div>
          <h2 id="commerce-heading">Commerce Operations</h2>
          <p className="muted">
            Manage your products and services, record daily sales and supplier purchases, keep customer and supplier
            contacts, and turn on stock tracking if you manage physical inventory.
          </p>
        </div>
        <div
          className="tablist"
          role="tablist"
          aria-label="Commerce sub-sections"
          onKeyDown={handleSubTabKeyDown}
        >
          {COMMERCE_TABS.map((t) => (
            <button
              key={t.id}
              id={`commerce-tab-${t.id}`}
              type="button"
              role="tab"
              tabIndex={subTab === t.id ? 0 : -1}
              aria-selected={subTab === t.id}
              aria-controls={`commerce-panel-${t.id}`}
              className={subTab === t.id ? "tab active" : "tab"}
              onClick={() => setSubTab(t.id)}
            >
              {t.label}
            </button>
          ))}
        </div>
      </div>

      {feedback ? (
        <p className={feedback.kind === "error" ? "alert alert-danger" : "alert alert-success"} role="status">
          {feedback.text}
        </p>
      ) : null}

      {error ? (
        <p className="alert alert-danger" role="alert">
          {error}
        </p>
      ) : null}

      {subTab === "catalog" ? (
        <div id="commerce-panel-catalog" role="tabpanel" aria-labelledby="commerce-tab-catalog" className="main-grid">
          <div className="split-layout">
            <article className="card card-dense cascade-reveal reveal-1">
              <div className="card-header">
                <h3>Product &amp; Service Catalog</h3>
                <div className="action-row">
                  <span className="status-pill status-active">ACTUAL: {filteredProducts.length} items</span>
                  {products.length > 0 ? (
                    <button
                      type="button"
                      className="btn-secondary"
                      onClick={() =>
                        downloadCsvFile(
                          "cuanih-catalog.csv",
                          ["Name", "Type", "Category", "SKU", "Unit", `Price (${tenant.currency})`, "Status"],
                          filteredProducts.map((p) => [
                            p.name,
                            p.kind,
                            p.category,
                            p.sku ?? "",
                            p.unit_of_measure,
                            p.default_price,
                            p.status,
                          ]),
                        )
                      }
                    >
                      Export CSV
                    </button>
                  ) : null}
                </div>
              </div>

              {products.length > 0 ? (
                <div className="form-row">
                  <div className="field">
                    <label htmlFor="prod-search">Search Catalog</label>
                    <input
                      id="prod-search"
                      type="search"
                      value={prodSearch}
                      onChange={(e) => {
                        setProdSearch(e.target.value);
                        setProdPage(1);
                      }}
                      placeholder="Filter by name, SKU, or category..."
                    />
                  </div>
                  <div className="field">
                    <label htmlFor="prod-status-filter">Status</label>
                    <select
                      id="prod-status-filter"
                      value={prodStatusFilter}
                      onChange={(e) => {
                        setProdStatusFilter(e.target.value as "all" | "active" | "archived");
                        setProdPage(1);
                      }}
                    >
                      <option value="all">All items</option>
                      <option value="active">Active only</option>
                      <option value="archived">Archived only</option>
                    </select>
                  </div>
                </div>
              ) : null}

              {loading ? (
                <div className="empty-state" role="status">
                  Loading tenant catalog...
                </div>
              ) : filteredProducts.length === 0 ? (
                <div className="empty-state">
                  {products.length === 0
                    ? "No products or services registered yet. Add your first catalog item on the right."
                    : "No catalog items match your search filter."}
                </div>
              ) : (
                <>
                  <div className="table-wrap">
                    <table className="data-table">
                      <thead>
                        <tr>
                          <th>Name</th>
                          <th>Status</th>
                          <th>SKU</th>
                          <th className="num">Default Price ({tenant.currency})</th>
                          {canWrite ? <th>Action</th> : null}
                        </tr>
                      </thead>
                      <tbody>
                        {pagedProducts.map((p) => (
                          <tr key={p.id}>
                            <td>
                              <div>{p.name}</div>
                              <div className="kpi-meta">
                                {p.kind} | {p.unit_of_measure}
                              </div>
                            </td>
                            <td>
                              <span
                                className={
                                  p.status === "archived"
                                    ? "status-pill status-idle"
                                    : "status-pill status-active"
                                }
                              >
                                {p.status.toUpperCase()}
                              </span>
                            </td>
                            <td className="mono">{p.sku ?? "none"}</td>
                            <td className="num">{p.default_price}</td>
                            {canWrite ? (
                              <td>
                                <div className="action-row">
                                  <button
                                    type="button"
                                    className="btn-secondary"
                                    onClick={() =>
                                      setEditingProd({
                                        id: p.id,
                                        name: p.name,
                                        category: p.category,
                                        sku: p.sku ?? "",
                                        unit_of_measure: p.unit_of_measure,
                                        default_price: p.default_price,
                                      })
                                    }
                                  >
                                    Edit
                                  </button>
                                  <button
                                    type="button"
                                    className="btn-secondary"
                                    onClick={() => void handleToggleProductStatus(p)}
                                  >
                                    {p.status === "archived" ? "Restore" : "Archive"}
                                  </button>
                                </div>
                              </td>
                            ) : null}
                          </tr>
                        ))}
                      </tbody>
                    </table>
                  </div>
                  {totalProdPages > 1 ? (
                    <div className="card-header">
                      <span className="kpi-meta">
                        Page {safeProdPage} of {totalProdPages}
                      </span>
                      <div className="action-row">
                        <button
                          type="button"
                          className="btn-secondary"
                          disabled={safeProdPage <= 1}
                          onClick={() => setProdPage((pg) => Math.max(1, pg - 1))}
                        >
                          Previous
                        </button>
                        <button
                          type="button"
                          className="btn-secondary"
                          disabled={safeProdPage >= totalProdPages}
                          onClick={() => setProdPage((pg) => Math.min(totalProdPages, pg + 1))}
                        >
                          Next
                        </button>
                      </div>
                    </div>
                  ) : null}

                  {editingProd ? (
                    <form className="form-stack" onSubmit={handleSaveEditProduct} noValidate>
                      <div className="card-header">
                        <h4>Edit Catalog Item</h4>
                        <button type="button" className="btn-secondary" onClick={() => setEditingProd(null)}>
                          Cancel
                        </button>
                      </div>
                      <div className="form-row">
                        <div className="field">
                          <label htmlFor="edit-prod-name">Name</label>
                          <input
                            id="edit-prod-name"
                            type="text"
                            value={editingProd.name}
                            onChange={(e) => setEditingProd({ ...editingProd, name: e.target.value })}
                            required
                          />
                        </div>
                        <div className="field">
                          <label htmlFor="edit-prod-category">Category</label>
                          <input
                            id="edit-prod-category"
                            type="text"
                            value={editingProd.category}
                            onChange={(e) => setEditingProd({ ...editingProd, category: e.target.value })}
                          />
                        </div>
                      </div>
                      <div className="form-row">
                        <div className="field">
                          <label htmlFor="edit-prod-sku">SKU (Optional)</label>
                          <input
                            id="edit-prod-sku"
                            type="text"
                            className="mono"
                            value={editingProd.sku}
                            onChange={(e) => setEditingProd({ ...editingProd, sku: e.target.value })}
                          />
                        </div>
                        <div className="field">
                          <label htmlFor="edit-prod-unit">Unit</label>
                          <input
                            id="edit-prod-unit"
                            type="text"
                            value={editingProd.unit_of_measure}
                            onChange={(e) => setEditingProd({ ...editingProd, unit_of_measure: e.target.value })}
                          />
                        </div>
                        <div className="field">
                          <label htmlFor="edit-prod-price">Default Price ({tenant.currency})</label>
                          <input
                            id="edit-prod-price"
                            type="text"
                            inputMode="decimal"
                            className="mono"
                            value={editingProd.default_price}
                            onChange={(e) => setEditingProd({ ...editingProd, default_price: e.target.value })}
                            required
                          />
                        </div>
                      </div>
                      <div className="action-row">
                        <button type="submit" className="btn-primary" disabled={savingEditProd}>
                          {savingEditProd ? "Saving..." : "Save Product Changes"}
                        </button>
                        <button type="button" className="btn-secondary" onClick={() => setEditingProd(null)}>
                          Cancel
                        </button>
                      </div>
                    </form>
                  ) : null}
                </>
              )}
            </article>

            <article className="card card-dense cascade-reveal reveal-2">
              <div className="card-header">
                <h3>Add Catalog Item</h3>
                <span className={canWrite ? "status-pill status-active" : "status-pill status-idle"}>
                  {canWrite ? "WRITE ENABLED" : "READ-ONLY ROLE"}
                </span>
              </div>

              {!canWrite ? (
                <div className="empty-state">
                  Your current role (<span className="mono">{tenant.role}</span>) does not include{" "}
                  <span className="mono">commerce:write</span>.
                </div>
              ) : (
                <form className="form-stack" onSubmit={handleCreateProduct} noValidate>
                  <div className="field">
                    <label htmlFor="prod-name">Item Name</label>
                    <input
                      id="prod-name"
                      type="text"
                      value={prodName}
                      onChange={(e) => setProdName(e.target.value)}
                      placeholder="Kopi Arabika 250g"
                      required
                    />
                  </div>
                  <div className="form-row">
                    <div className="field">
                      <label htmlFor="prod-kind">Kind</label>
                      <select
                        id="prod-kind"
                        value={prodKind}
                        onChange={(e) => setProdKind(e.target.value as "product" | "service")}
                      >
                        <option value="product">Product</option>
                        <option value="service">Service</option>
                      </select>
                    </div>
                    <div className="field">
                      <label htmlFor="prod-unit">Unit</label>
                      <input
                        id="prod-unit"
                        type="text"
                        value={prodUnit}
                        onChange={(e) => setProdUnit(e.target.value)}
                        placeholder="pcs"
                      />
                    </div>
                  </div>
                  <div className="form-row">
                    <div className="field">
                      <label htmlFor="prod-sku">SKU (Optional)</label>
                      <input
                        id="prod-sku"
                        type="text"
                        className="mono"
                        value={prodSku}
                        onChange={(e) => setProdSku(e.target.value)}
                        placeholder="SKU-001"
                      />
                    </div>
                    <div className="field">
                      <label htmlFor="prod-price">Default Price ({tenant.currency})</label>
                      <input
                        id="prod-price"
                        type="text"
                        inputMode="decimal"
                        className="mono"
                        value={prodPrice}
                        onChange={(e) => setProdPrice(e.target.value)}
                        placeholder="45000.00"
                        required
                      />
                    </div>
                  </div>
                  <div className="field">
                    <label htmlFor="prod-category">Category</label>
                    <input
                      id="prod-category"
                      type="text"
                      value={prodCategory}
                      onChange={(e) => setProdCategory(e.target.value)}
                    />
                  </div>
                  <button type="submit" className="btn-primary" disabled={savingProd}>
                    {savingProd ? "Saving Item..." : "Save Catalog Item"}
                  </button>
                </form>
              )}
            </article>
          </div>

          <div className="split-layout">
            <article className="card card-dense cascade-reveal reveal-3">
              <div className="card-header">
                <h3>Recent Sales Ledger</h3>
                <span className="status-pill status-active">ACTUAL: {sales.length} orders</span>
              </div>

              {sales.length === 0 ? (
                <div className="empty-state">No sales recorded yet for this tenant.</div>
              ) : (
                <div className="table-wrap">
                  <table className="data-table">
                    <thead>
                      <tr>
                        <th>Occurred (UTC)</th>
                        <th>Source</th>
                        <th>Status</th>
                        <th className="num">Total ({tenant.currency})</th>
                      </tr>
                    </thead>
                    <tbody>
                      {sales.map((s) => (
                        <tr key={s.id}>
                          <td className="mono">{s.occurred_at.slice(0, 19).replace("T", " ")}</td>
                          <td>
                            <span
                              className={
                                s.source_type === "demo" ? "status-pill status-warning" : "status-pill status-info"
                              }
                            >
                              {s.source_type.toUpperCase()}
                            </span>
                          </td>
                          <td>
                            <span className="status-pill status-active">{s.status.toUpperCase()}</span>
                          </td>
                          <td className="num">{s.total_amount}</td>
                        </tr>
                      ))}
                    </tbody>
                  </table>
                </div>
              )}
            </article>

            <article className="card card-dense cascade-reveal reveal-4">
              <div className="card-header">
                <h3>Record Manual Sale</h3>
                <span className="status-pill status-info">EXACT PRICING</span>
              </div>

              {!canWrite ? (
                <div className="empty-state">
                  Your current role (<span className="mono">{tenant.role}</span>) has view-only access here. Ask the
                  business owner if you need permission to record sales.
                </div>
              ) : products.length === 0 ? (
                <div className="empty-state">Create at least one catalog item before recording a sale.</div>
              ) : (
                <form className="form-stack" onSubmit={handleCreateSale} noValidate>
                  <div className="field">
                    <label htmlFor="sale-product">Product / Service</label>
                    <select
                      id="sale-product"
                      value={saleProductId}
                      onChange={(e) => {
                        const nextId = e.target.value;
                        setSaleProductId(nextId);
                        const match = products.find((p) => p.id === nextId);
                        if (match) setSaleUnitPrice(match.default_price);
                      }}
                    >
                      {products.map((p) => (
                        <option key={p.id} value={p.id}>
                          {p.name} ({tenant.currency} {p.default_price})
                        </option>
                      ))}
                    </select>
                  </div>
                  <div className="form-row">
                    <div className="field">
                      <label htmlFor="sale-qty">Quantity</label>
                      <input
                        id="sale-qty"
                        type="text"
                        inputMode="decimal"
                        className="mono"
                        value={saleQty}
                        onChange={(e) => setSaleQty(e.target.value)}
                        required
                      />
                    </div>
                    <div className="field">
                      <label htmlFor="sale-price">Unit Price ({tenant.currency})</label>
                      <input
                        id="sale-price"
                        type="text"
                        inputMode="decimal"
                        className="mono"
                        value={saleUnitPrice}
                        onChange={(e) => setSaleUnitPrice(e.target.value)}
                        required
                      />
                    </div>
                  </div>
                  <button type="submit" className="btn-primary" disabled={savingSale}>
                    {savingSale ? "Recording Sale..." : "Record Sale"}
                  </button>
                </form>
              )}
            </article>
          </div>
        </div>
      ) : null}

      {subTab === "parties" ? (
        <div id="commerce-panel-parties" role="tabpanel" aria-labelledby="commerce-tab-parties" className="workspace-columns">
          <article className="card card-dense cascade-reveal reveal-1">
            <div className="card-header">
              <h3>Customers ({customers.length})</h3>
              <span className="status-pill status-active">ACTUAL</span>
            </div>
            {customers.length === 0 ? (
              <div className="empty-state">No customers recorded yet for this tenant.</div>
            ) : (
              <div className="table-wrap">
                <table className="data-table">
                  <thead>
                    <tr>
                      <th>Name</th>
                      <th>Contact</th>
                      <th>Status</th>
                      {canWrite ? <th>Action</th> : null}
                    </tr>
                  </thead>
                  <tbody>
                    {customers.map((c) => (
                      <tr key={c.id}>
                        <td>{c.display_name}</td>
                        <td>{c.contact_info || "none"}</td>
                        <td>
                          <span
                            className={
                              c.status === "archived" ? "status-pill status-idle" : "status-pill status-active"
                            }
                          >
                            {c.status.toUpperCase()}
                          </span>
                        </td>
                        {canWrite ? (
                          <td>
                            <div className="action-row">
                              <button
                                type="button"
                                className="btn-secondary"
                                onClick={() =>
                                  setEditingCust({
                                    id: c.id,
                                    display_name: c.display_name,
                                    contact_info: c.contact_info || "",
                                  })
                                }
                              >
                                Edit
                              </button>
                              <button
                                type="button"
                                className="btn-secondary"
                                onClick={() => void handleToggleCustomerStatus(c)}
                              >
                                {c.status === "archived" ? "Restore" : "Archive"}
                              </button>
                            </div>
                          </td>
                        ) : null}
                      </tr>
                    ))}
                  </tbody>
                </table>
              </div>
            )}

            {editingCust ? (
              <form className="form-stack" onSubmit={handleSaveEditCustomer} noValidate>
                <div className="card-header">
                  <h4>Edit Customer</h4>
                  <button type="button" className="btn-secondary" onClick={() => setEditingCust(null)}>
                    Cancel
                  </button>
                </div>
                <div className="form-row">
                  <div className="field">
                    <label htmlFor="edit-cust-name">Customer Name</label>
                    <input
                      id="edit-cust-name"
                      type="text"
                      value={editingCust.display_name}
                      onChange={(e) => setEditingCust({ ...editingCust, display_name: e.target.value })}
                      required
                    />
                  </div>
                  <div className="field">
                    <label htmlFor="edit-cust-contact">Contact</label>
                    <input
                      id="edit-cust-contact"
                      type="text"
                      value={editingCust.contact_info}
                      onChange={(e) => setEditingCust({ ...editingCust, contact_info: e.target.value })}
                    />
                  </div>
                </div>
                <div className="action-row">
                  <button type="submit" className="btn-primary" disabled={savingEditCust}>
                    {savingEditCust ? "Saving..." : "Save Customer"}
                  </button>
                  <button type="button" className="btn-secondary" onClick={() => setEditingCust(null)}>
                    Cancel
                  </button>
                </div>
              </form>
            ) : null}

            {canWrite ? (
              <form className="form-stack" onSubmit={handleCreateCustomer} noValidate>
                <div className="form-row">
                  <div className="field">
                    <label htmlFor="cust-name">Customer Name</label>
                    <input
                      id="cust-name"
                      type="text"
                      value={custName}
                      onChange={(e) => setCustName(e.target.value)}
                      placeholder="Warung Kopi Nusantara"
                      required
                    />
                  </div>
                  <div className="field">
                    <label htmlFor="cust-contact">Contact (Optional)</label>
                    <input
                      id="cust-contact"
                      type="text"
                      value={custContact}
                      onChange={(e) => setCustContact(e.target.value)}
                      placeholder="0812-0000-1111"
                    />
                  </div>
                </div>
                <button type="submit" className="btn-primary">
                  Add Customer
                </button>
              </form>
            ) : (
              <p className="muted">Adding customers requires the commerce:write permission.</p>
            )}
          </article>

          <article className="card card-dense cascade-reveal reveal-2">
            <div className="card-header">
              <h3>Suppliers ({suppliers.length})</h3>
              <span className="status-pill status-active">ACTUAL</span>
            </div>
            {suppliers.length === 0 ? (
              <div className="empty-state">No suppliers recorded yet for this tenant.</div>
            ) : (
              <div className="table-wrap">
                <table className="data-table">
                  <thead>
                    <tr>
                      <th>Name</th>
                      <th>Contact</th>
                      <th>Status</th>
                      {canWrite ? <th>Action</th> : null}
                    </tr>
                  </thead>
                  <tbody>
                    {suppliers.map((s) => (
                      <tr key={s.id}>
                        <td>{s.display_name}</td>
                        <td>{s.contact_info || "none"}</td>
                        <td>
                          <span
                            className={
                              s.status === "archived" ? "status-pill status-idle" : "status-pill status-active"
                            }
                          >
                            {s.status.toUpperCase()}
                          </span>
                        </td>
                        {canWrite ? (
                          <td>
                            <div className="action-row">
                              <button
                                type="button"
                                className="btn-secondary"
                                onClick={() =>
                                  setEditingSup({
                                    id: s.id,
                                    display_name: s.display_name,
                                    contact_info: s.contact_info || "",
                                  })
                                }
                              >
                                Edit
                              </button>
                              <button
                                type="button"
                                className="btn-secondary"
                                onClick={() => void handleToggleSupplierStatus(s)}
                              >
                                {s.status === "archived" ? "Restore" : "Archive"}
                              </button>
                            </div>
                          </td>
                        ) : null}
                      </tr>
                    ))}
                  </tbody>
                </table>
              </div>
            )}

            {editingSup ? (
              <form className="form-stack" onSubmit={handleSaveEditSupplier} noValidate>
                <div className="card-header">
                  <h4>Edit Supplier</h4>
                  <button type="button" className="btn-secondary" onClick={() => setEditingSup(null)}>
                    Cancel
                  </button>
                </div>
                <div className="form-row">
                  <div className="field">
                    <label htmlFor="edit-sup-name">Supplier Name</label>
                    <input
                      id="edit-sup-name"
                      type="text"
                      value={editingSup.display_name}
                      onChange={(e) => setEditingSup({ ...editingSup, display_name: e.target.value })}
                      required
                    />
                  </div>
                  <div className="field">
                    <label htmlFor="edit-sup-contact">Contact</label>
                    <input
                      id="edit-sup-contact"
                      type="text"
                      value={editingSup.contact_info}
                      onChange={(e) => setEditingSup({ ...editingSup, contact_info: e.target.value })}
                    />
                  </div>
                </div>
                <div className="action-row">
                  <button type="submit" className="btn-primary" disabled={savingEditSup}>
                    {savingEditSup ? "Saving..." : "Save Supplier"}
                  </button>
                  <button type="button" className="btn-secondary" onClick={() => setEditingSup(null)}>
                    Cancel
                  </button>
                </div>
              </form>
            ) : null}

            {canWrite ? (
              <form className="form-stack" onSubmit={handleCreateSupplier} noValidate>
                <div className="form-row">
                  <div className="field">
                    <label htmlFor="sup-name">Supplier Name</label>
                    <input
                      id="sup-name"
                      type="text"
                      value={supName}
                      onChange={(e) => setSupName(e.target.value)}
                      placeholder="PT Roastery Gayo"
                      required
                    />
                  </div>
                  <div className="field">
                    <label htmlFor="sup-contact">Contact (Optional)</label>
                    <input
                      id="sup-contact"
                      type="text"
                      value={supContact}
                      onChange={(e) => setSupContact(e.target.value)}
                      placeholder="sales@roastery.id"
                    />
                  </div>
                </div>
                <button type="submit" className="btn-primary">
                  Add Supplier
                </button>
              </form>
            ) : (
              <p className="muted">Adding suppliers requires the commerce:write permission.</p>
            )}
          </article>
        </div>
      ) : null}

      {subTab === "purchases" ? (
        <div id="commerce-panel-purchases" role="tabpanel" aria-labelledby="commerce-tab-purchases" className="split-layout">
          <article className="card card-dense cascade-reveal reveal-1">
            <div className="card-header">
              <h3>Purchases Ledger ({purchases.length})</h3>
              <span className="status-pill status-active">ACTUAL</span>
            </div>
            {purchases.length === 0 ? (
              <div className="empty-state">No purchases recorded yet for this tenant.</div>
            ) : (
              <div className="table-wrap">
                <table className="data-table">
                  <thead>
                    <tr>
                      <th>Occurred (UTC)</th>
                      <th>Source</th>
                      <th>Status</th>
                      <th className="num">Total Cost ({tenant.currency})</th>
                    </tr>
                  </thead>
                  <tbody>
                    {purchases.map((p) => (
                      <tr key={p.id}>
                        <td className="mono">{p.occurred_at.slice(0, 19).replace("T", " ")}</td>
                        <td>
                          <span className="status-pill status-info">{p.source_type.toUpperCase()}</span>
                        </td>
                        <td>
                          <span className="status-pill status-active">{p.status.toUpperCase()}</span>
                        </td>
                        <td className="num">{p.total_amount}</td>
                      </tr>
                    ))}
                  </tbody>
                </table>
              </div>
            )}
          </article>

          <article className="card card-dense cascade-reveal reveal-2">
            <div className="card-header">
              <h3>Record Manual Purchase</h3>
              <span className={canWrite ? "status-pill status-active" : "status-pill status-idle"}>
                {canWrite ? "WRITE ENABLED" : "READ-ONLY"}
              </span>
            </div>
            {!canWrite ? (
              <div className="empty-state">Recording purchases requires the commerce:write permission.</div>
            ) : products.length === 0 ? (
              <div className="empty-state">Create at least one product before recording a purchase.</div>
            ) : (
              <form className="form-stack" onSubmit={handleCreatePurchase} noValidate>
                <div className="field">
                  <label htmlFor="purch-sup">Supplier (Optional)</label>
                  <select
                    id="purch-sup"
                    value={purchSupplierId}
                    onChange={(e) => setPurchSupplierId(e.target.value)}
                  >
                    <option value="">Unspecified supplier</option>
                    {suppliers.map((s) => (
                      <option key={s.id} value={s.id}>
                        {s.display_name}
                      </option>
                    ))}
                  </select>
                </div>
                <div className="field">
                  <label htmlFor="purch-prod">Product</label>
                  <select
                    id="purch-prod"
                    value={purchProductId}
                    onChange={(e) => setPurchProductId(e.target.value)}
                  >
                    {products.map((p) => (
                      <option key={p.id} value={p.id}>
                        {p.name} ({p.unit_of_measure})
                      </option>
                    ))}
                  </select>
                </div>
                <div className="form-row">
                  <div className="field">
                    <label htmlFor="purch-qty">Quantity</label>
                    <input
                      id="purch-qty"
                      type="text"
                      inputMode="decimal"
                      className="mono"
                      value={purchQty}
                      onChange={(e) => setPurchQty(e.target.value)}
                      required
                    />
                  </div>
                  <div className="field">
                    <label htmlFor="purch-cost">Unit Cost ({tenant.currency})</label>
                    <input
                      id="purch-cost"
                      type="text"
                      inputMode="decimal"
                      className="mono"
                      value={purchUnitCost}
                      onChange={(e) => setPurchUnitCost(e.target.value)}
                      required
                    />
                  </div>
                </div>
                <button type="submit" className="btn-primary" disabled={savingPurch}>
                  {savingPurch ? "Recording Purchase..." : "Record Purchase"}
                </button>
              </form>
            )}
          </article>
        </div>
      ) : null}

      {subTab === "inventory" ? (
        <div id="commerce-panel-inventory" role="tabpanel" aria-labelledby="commerce-tab-inventory" className="main-grid">
          <article className="card cascade-reveal reveal-1">
            <div className="card-header">
              <div>
                <h3>Inventory Tracking Settings</h3>
                <p className="muted">
                  Turn this on only if your business keeps physical stock on shelves. Service-based businesses can
                  leave inventory tracking turned off.
                </p>
              </div>
              <span className={inventoryEnabled ? "status-pill status-active" : "status-pill status-warning"}>
                {inventoryEnabled ? "INVENTORY: ON" : "INVENTORY: OFF"}
              </span>
            </div>
            <div className="action-row">
              {canManage ? (
                <button
                  type="button"
                  className={inventoryEnabled ? "btn-secondary" : "btn-primary"}
                  disabled={togglingCap}
                  onClick={() => void handleToggleInventory(!inventoryEnabled)}
                >
                  {togglingCap
                    ? "Updating..."
                    : inventoryEnabled
                      ? "Turn Off Inventory Tracking"
                      : "Turn On Inventory Tracking"}
                </button>
              ) : (
                <span className="muted">Only the business owner can change inventory tracking settings.</span>
              )}
            </div>
          </article>

          {!inventoryEnabled ? (
            <div className="alert alert-warning" role="note">
              Inventory tracking is currently turned off for this business. Turn it on above (owner access) if you
              want to log stock-in, stock-out, and stock adjustments.
            </div>
          ) : (
            <div className="split-layout">
              <article className="card card-dense cascade-reveal reveal-2">
                <div className="card-header">
                  <h3>Stock Movements ({stockMovements.length})</h3>
                  <span className="status-pill status-active">ACTUAL</span>
                </div>
                {stockMovements.length === 0 ? (
                  <div className="empty-state">No stock movements recorded yet.</div>
                ) : (
                  <div className="table-wrap">
                    <table className="data-table">
                      <thead>
                        <tr>
                          <th>Occurred (UTC)</th>
                          <th>Product</th>
                          <th>Type</th>
                          <th className="num">Delta</th>
                        </tr>
                      </thead>
                      <tbody>
                        {stockMovements.map((m) => (
                          <tr key={m.id}>
                            <td className="mono">{m.occurred_at.slice(0, 19).replace("T", " ")}</td>
                            <td>{productNameById.get(m.product_id) ?? m.product_id.slice(0, 8)}</td>
                            <td>
                              <span
                                className={
                                  m.movement_type === "in"
                                    ? "status-pill status-active"
                                    : m.movement_type === "out"
                                      ? "status-pill status-warning"
                                      : "status-pill status-info"
                                }
                              >
                                {m.movement_type.toUpperCase()}
                              </span>
                            </td>
                            <td className="num">{m.quantity_delta}</td>
                          </tr>
                        ))}
                      </tbody>
                    </table>
                  </div>
                )}
              </article>

              <article className="card card-dense cascade-reveal reveal-3">
                <div className="card-header">
                  <h3>Record Stock Movement</h3>
                  <span className={canWrite ? "status-pill status-active" : "status-pill status-idle"}>
                    {canWrite ? "WRITE ENABLED" : "READ-ONLY"}
                  </span>
                </div>
                {!canWrite ? (
                  <div className="empty-state">Requires commerce:write permission.</div>
                ) : products.length === 0 ? (
                  <div className="empty-state">Create at least one product first.</div>
                ) : (
                  <form className="form-stack" onSubmit={handleCreateStockMovement} noValidate>
                    <div className="field">
                      <label htmlFor="mv-prod">Product</label>
                      <select id="mv-prod" value={mvProductId} onChange={(e) => setMvProductId(e.target.value)}>
                        {products.map((p) => (
                          <option key={p.id} value={p.id}>
                            {p.name} ({p.unit_of_measure})
                          </option>
                        ))}
                      </select>
                    </div>
                    <div className="form-row">
                      <div className="field">
                        <label htmlFor="mv-type">Movement Type</label>
                        <select
                          id="mv-type"
                          value={mvType}
                          onChange={(e) => setMvType(e.target.value as "in" | "out" | "adjustment")}
                        >
                          <option value="in">Stock In (+)</option>
                          <option value="out">Stock Out (-)</option>
                          <option value="adjustment">Adjustment</option>
                        </select>
                      </div>
                      <div className="field">
                        <label htmlFor="mv-delta">Quantity Delta</label>
                        <input
                          id="mv-delta"
                          type="text"
                          inputMode="decimal"
                          className="mono"
                          value={mvQtyDelta}
                          onChange={(e) => setMvQtyDelta(e.target.value)}
                          placeholder="10 or -5"
                          required
                        />
                      </div>
                    </div>
                    <div className="field">
                      <label htmlFor="mv-ref">Reference Note (Optional)</label>
                      <input
                        id="mv-ref"
                        type="text"
                        value={mvRef}
                        onChange={(e) => setMvRef(e.target.value)}
                        placeholder="PO-2026-001 or Stock Opname"
                      />
                    </div>
                    <button type="submit" className="btn-primary" disabled={savingMv}>
                      {savingMv ? "Recording..." : "Record Stock Movement"}
                    </button>
                  </form>
                )}
              </article>
            </div>
          )}
        </div>
      ) : null}
    </section>
  );
}
