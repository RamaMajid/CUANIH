"use client";

import { FormEvent, useCallback, useEffect, useState } from "react";

import {
  createProduct,
  createSale,
  listProducts,
  listSales,
  Product,
  Sale,
  TenantContextResponse,
} from "@/lib/api-client";

interface CommerceSectionProps {
  tenant: TenantContextResponse;
}

export function CommerceSection({ tenant }: CommerceSectionProps) {
  const canWrite = tenant.permissions.includes("commerce:write");

  const [loading, setLoading] = useState(true);
  const [error, setError] = useState<string | null>(null);
  const [feedback, setFeedback] = useState<{ kind: "success" | "error"; text: string } | null>(null);

  const [products, setProducts] = useState<Product[]>([]);
  const [sales, setSales] = useState<Sale[]>([]);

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

  const loadData = useCallback(async () => {
    setLoading(true);
    setError(null);
    const [pRes, sRes] = await Promise.all([listProducts(tenant.tenant_id), listSales(tenant.tenant_id)]);
    if (!pRes.ok) {
      setError(`${pRes.error.code}: ${pRes.error.message}`);
      setLoading(false);
      return;
    }
    if (!sRes.ok) {
      setError(`${sRes.error.code}: ${sRes.error.message}`);
      setLoading(false);
      return;
    }
    setProducts(pRes.data.items);
    setSales(sRes.data.items);
    if (pRes.data.items.length > 0 && !saleProductId) {
      setSaleProductId(pRes.data.items[0].id);
      setSaleUnitPrice(pRes.data.items[0].default_price);
    }
    setLoading(false);
  }, [tenant.tenant_id, saleProductId]);

  useEffect(() => {
    void loadData();
  }, [loadData]);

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
    setFeedback({
      kind: "success",
      text: `Recorded sale (${tenant.currency} ${res.data.total_amount}).`,
    });
    await loadData();
  }

  return (
    <section aria-labelledby="commerce-heading" className="main-grid">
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

      <div className="split-layout">
        <article className="card">
          <div className="card-header">
            <h2 id="commerce-heading">Product &amp; Service Catalog</h2>
            <span className="status-pill status-active">ACTUAL: {products.length} items</span>
          </div>

          {loading ? (
            <div className="empty-state" role="status">
              Loading tenant catalog...
            </div>
          ) : products.length === 0 ? (
            <div className="empty-state">
              No products or services registered yet. Add your first catalog item on the right.
            </div>
          ) : (
            <div className="table-wrap">
              <table className="data-table">
                <thead>
                  <tr>
                    <th>Name</th>
                    <th>Type</th>
                    <th>SKU</th>
                    <th>Unit</th>
                    <th className="num">Default Price ({tenant.currency})</th>
                  </tr>
                </thead>
                <tbody>
                  {products.map((p) => (
                    <tr key={p.id}>
                      <td>{p.name}</td>
                      <td>
                        <span className="status-pill status-idle">{p.kind}</span>
                      </td>
                      <td className="mono">{p.sku ?? "none"}</td>
                      <td>{p.unit_of_measure}</td>
                      <td className="num">{p.default_price}</td>
                    </tr>
                  ))}
                </tbody>
              </table>
            </div>
          )}
        </article>

        <article className="card">
          <div className="card-header">
            <h3>Add Catalog Item</h3>
            <span className={canWrite ? "status-pill status-active" : "status-pill status-idle"}>
              {canWrite ? "WRITE ENABLED" : "READ-ONLY ROLE"}
            </span>
          </div>

          {!canWrite ? (
            <div className="empty-state">
              Your current role (<span className="mono">{tenant.role}</span>) does not include{" "}
              <span className="mono">commerce:write</span>. Switch to an owner or staff membership to add items.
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
        <article className="card">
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

        <article className="card">
          <div className="card-header">
            <h3>Record Manual Sale</h3>
            <span className="status-pill status-info">DECIMAL SAFE</span>
          </div>

          {!canWrite ? (
            <div className="empty-state">Recording sales requires the commerce:write permission.</div>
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
    </section>
  );
}

