"use client";

import { ChangeEvent, FormEvent, useCallback, useEffect, useState } from "react";

import {
  createClientRequestId,
  DataImportRecord,
  DatasetRecord,
  importCsv,
  ImportRowError,
  listDatasets,
  listImportErrors,
  listImports,
  TenantContextResponse,
} from "@/lib/api-client";

interface ImportsSectionProps {
  tenant: TenantContextResponse;
}

const SAMPLE_PRODUCTS_CSV = `name,kind,category,sku,unit_of_measure,default_price
Beras Pandan 5kg,product,Staples,BRS-005,bag,75000.00
Bad Row Missing Price,product,Staples,BAD-001,pcs,-100`;

export function ImportsSection({ tenant }: ImportsSectionProps) {
  const canWrite = tenant.permissions.includes("commerce:write");

  const [loading, setLoading] = useState(true);
  const [error, setError] = useState<string | null>(null);
  const [feedback, setFeedback] = useState<{ kind: "success" | "error"; text: string } | null>(null);

  const [imports, setImports] = useState<DataImportRecord[]>([]);
  const [datasets, setDatasets] = useState<DatasetRecord[]>([]);
  const [selectedImportId, setSelectedImportId] = useState<string | null>(null);
  const [rowErrors, setRowErrors] = useState<ImportRowError[]>([]);
  const [errorsLoading, setErrorsLoading] = useState(false);

  const [targetEntity, setTargetEntity] = useState<"products" | "sales">("products");
  const [sourceType, setSourceType] = useState<"import" | "demo">("import");
  const [fileName, setFileName] = useState("catalog-upload.csv");
  const [csvContent, setCsvContent] = useState("");
  const [submitting, setSubmitting] = useState(false);

  const loadImports = useCallback(async () => {
    setLoading(true);
    setError(null);
    const [impRes, dsRes] = await Promise.all([listImports(tenant.tenant_id), listDatasets(tenant.tenant_id)]);
    if (!impRes.ok) {
      setError(`${impRes.error.code}: ${impRes.error.message}`);
      setLoading(false);
      return;
    }
    setImports(impRes.data.items);
    setDatasets(dsRes.ok ? dsRes.data.items : []);
    setLoading(false);
  }, [tenant.tenant_id]);

  useEffect(() => {
    let cancelled = false;
    void Promise.resolve().then(() => {
      if (!cancelled) void loadImports();
    });
    return () => {
      cancelled = true;
    };
  }, [loadImports]);

  async function inspectErrors(importId: string) {
    setSelectedImportId(importId);
    setErrorsLoading(true);
    const res = await listImportErrors(tenant.tenant_id, importId);
    setErrorsLoading(false);
    if (res.ok) {
      setRowErrors(res.data.items);
    } else {
      setRowErrors([]);
    }
  }

  async function handleFileSelect(e: ChangeEvent<HTMLInputElement>) {
    setFeedback(null);
    const file = e.target.files?.[0];
    if (!file) {
      return;
    }
    if (file.size > 2 * 1024 * 1024) {
      setFeedback({ kind: "error", text: "CSV file exceeds the 2 MB upload limit." });
      return;
    }
    if (!file.name.toLowerCase().endsWith(".csv") && file.type && !file.type.includes("csv") && !file.type.includes("text")) {
      setFeedback({ kind: "error", text: "Please select a valid .csv file." });
      return;
    }
    const text = await file.text();
    setFileName(file.name);
    setCsvContent(text);
    setFeedback({ kind: "success", text: `Loaded "${file.name}" (${file.size.toLocaleString()} bytes). Review and click Validate & Import CSV.` });
  }

  async function handleImport(e: FormEvent<HTMLFormElement>) {
    e.preventDefault();
    setFeedback(null);
    if (!csvContent.trim()) {
      setFeedback({ kind: "error", text: "Paste CSV content before submitting." });
      return;
    }
    setSubmitting(true);
    const res = await importCsv(
      tenant.tenant_id,
      {
        entity_type: targetEntity,
        source_name: fileName.trim() || "upload.csv",
        source_type: sourceType,
        csv_content: csvContent,
      },
      createClientRequestId(),
    );
    setSubmitting(false);
    if (!res.ok) {
      setFeedback({ kind: "error", text: `${res.error.code}: ${res.error.message}` });
      return;
    }
    const imp = res.data.import;
    setFeedback({
      kind: "success",
      text: `Import ${imp.status}: ${imp.valid_rows} valid row(s), ${imp.error_rows} error row(s).`,
    });
    await loadImports();
    if (imp.error_rows > 0) {
      await inspectErrors(imp.id);
    }
  }

  return (
    <section aria-labelledby="imports-heading" className="main-grid">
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
        <article className="card card-dense cascade-reveal reveal-0">
          <div className="card-header">
            <div>
              <h2 id="imports-heading">CSV Import History &amp; Row Check</h2>
              <p className="muted">
                Upload spreadsheets of products or sales in bulk. CUANIH checks every row for mistakes and skips bad
                rows without breaking your existing records.
              </p>
            </div>
            <span className="status-pill status-info">DUPLICATE SAFE</span>
          </div>

          <details className="formula-disclosure">
            <summary>How duplicate protection &amp; row checks work</summary>
            <div className="formula-body">
              <span>
                Each uploaded file receives a content fingerprint so re-uploading the same file will not create
                duplicate entries. Rows with missing names or invalid prices are logged separately so you can review
                and fix them cleanly.
              </span>
              <span className="formula-code">Idempotency: SHA-256 content hash + client request key</span>
            </div>
          </details>

          {loading ? (
            <div className="empty-state" role="status">
              Loading import batches...
            </div>
          ) : imports.length === 0 ? (
            <div className="empty-state">No CSV imports recorded yet for this tenant.</div>
          ) : (
            <div className="table-wrap">
              <table className="data-table">
                <thead>
                  <tr>
                    <th>File</th>
                    <th>Origin</th>
                    <th>Status</th>
                    <th className="num">Valid / Err</th>
                    <th>Action</th>
                  </tr>
                </thead>
                <tbody>
                  {imports.map((imp) => (
                    <tr key={imp.id}>
                      <td>
                        <div>{imp.source_name}</div>
                        <div className="kpi-meta mono">{imp.entity_type}</div>
                      </td>
                      <td>
                        <span
                          className={
                            imp.source_type === "demo" ? "status-pill status-warning" : "status-pill status-active"
                          }
                        >
                          {imp.source_type.toUpperCase()}
                        </span>
                      </td>
                      <td>
                        <span
                          className={
                            imp.error_rows > 0 ? "status-pill status-warning" : "status-pill status-active"
                          }
                        >
                          {imp.status.toUpperCase()}
                        </span>
                      </td>
                      <td className="num">
                        {imp.valid_rows} / {imp.error_rows}
                      </td>
                      <td>
                        <button
                          type="button"
                          className="btn-secondary"
                          onClick={() => void inspectErrors(imp.id)}
                          disabled={imp.error_rows === 0}
                        >
                          {imp.error_rows > 0 ? "Inspect Errors" : "Clean"}
                        </button>
                      </td>
                    </tr>
                  ))}
                </tbody>
              </table>
            </div>
          )}

          {selectedImportId ? (
            <div className="card card-subtle">
              <div className="card-header">
                <h3>Row-Level Errors</h3>
                <button type="button" className="btn-secondary" onClick={() => setSelectedImportId(null)}>
                  Close
                </button>
              </div>
              {errorsLoading ? (
                <p className="muted">Loading row errors...</p>
              ) : rowErrors.length === 0 ? (
                <p className="muted">No row errors recorded for this batch.</p>
              ) : (
                <div className="table-wrap">
                  <table className="data-table">
                    <thead>
                      <tr>
                        <th className="num">Row</th>
                        <th>Field</th>
                        <th>Code</th>
                        <th>Reason</th>
                      </tr>
                    </thead>
                    <tbody>
                      {rowErrors.map((err) => (
                        <tr key={err.id}>
                          <td className="num">{err.row_number}</td>
                          <td className="mono">{err.field_name}</td>
                          <td className="mono">{err.error_code}</td>
                          <td>{err.message}</td>
                        </tr>
                      ))}
                    </tbody>
                  </table>
                </div>
              )}
            </div>
          ) : null}
        </article>

        <article className="card card-dense cascade-reveal reveal-1">
          <div className="card-header">
            <h3>Run Validated CSV Import</h3>
            <span className={canWrite ? "status-pill status-active" : "status-pill status-idle"}>
              {canWrite ? "WRITE ENABLED" : "READ-ONLY"}
            </span>
          </div>

          {!canWrite ? (
            <div className="empty-state">
              Your current role (<span className="mono">{tenant.role}</span>) has view-only access here. Ask the
              business owner if you need permission to upload CSV files.
            </div>
          ) : (
            <form className="form-stack" onSubmit={handleImport} noValidate>
              <div className="form-row">
                <div className="field">
                  <label htmlFor="imp-entity">Target Entity</label>
                  <select
                    id="imp-entity"
                    value={targetEntity}
                    onChange={(e) => setTargetEntity(e.target.value as "products" | "sales")}
                  >
                    <option value="products">Products</option>
                    <option value="sales">Sales</option>
                  </select>
                </div>
                <div className="field">
                  <label htmlFor="imp-origin">Data Source Origin</label>
                  <select
                    id="imp-origin"
                    value={sourceType}
                    onChange={(e) => setSourceType(e.target.value as "import" | "demo")}
                  >
                    <option value="import">Production Import (Actual)</option>
                    <option value="demo">Demo (Non-Production Sample)</option>
                  </select>
                </div>
              </div>

              {sourceType === "demo" ? (
                <p className="alert alert-warning" role="note">
                  DEMO origin selected: imported records are visibly labelled as non-production and excluded from
                  production analytics by default.
                </p>
              ) : null}

              <div className="field">
                <label htmlFor="imp-file-upload">Upload CSV File (max 2 MB)</label>
                <input
                  id="imp-file-upload"
                  type="file"
                  accept=".csv,text/csv"
                  onChange={(e) => void handleFileSelect(e)}
                />
              </div>

              <div className="field">
                <label htmlFor="imp-file">File Name</label>
                <input
                  id="imp-file"
                  type="text"
                  value={fileName}
                  onChange={(e) => setFileName(e.target.value)}
                />
              </div>

              <div className="field">
                <label htmlFor="imp-csv">CSV Payload</label>
                <textarea
                  id="imp-csv"
                  value={csvContent}
                  onChange={(e) => setCsvContent(e.target.value)}
                  placeholder="name,kind,category,sku,unit_of_measure,default_price"
                />
              </div>

              <div className="action-row">
                <button type="submit" className="btn-primary" disabled={submitting}>
                  {submitting ? "Importing..." : "Validate & Import CSV"}
                </button>
                <button
                  type="button"
                  className="btn-secondary"
                  onClick={() => {
                    setTargetEntity("products");
                    setSourceType("demo");
                    setFileName("demo-validation-sample.csv");
                    setCsvContent(SAMPLE_PRODUCTS_CSV);
                  }}
                >
                  Load Demo Sample CSV
                </button>
              </div>
            </form>
          )}
        </article>
      </div>

      <article className="card card-dense cascade-reveal reveal-2">
        <div className="card-header">
          <div>
            <h3>Saved Datasets ({datasets.length})</h3>
            <p className="muted">
              Verified data snapshots ready for forecasting and analytics. Demo uploads stay separated from real
              business records.
            </p>
          </div>
          <span className="status-pill status-info">QUALITY CHECKED</span>
        </div>
        {datasets.length === 0 ? (
          <div className="empty-state">No quality-gated datasets registered yet for this tenant.</div>
        ) : (
          <div className="table-wrap">
            <table className="data-table">
              <thead>
                <tr>
                  <th>Dataset</th>
                  <th>Version</th>
                  <th>Origin</th>
                  <th>Quality Gate</th>
                  <th className="num">Rows</th>
                </tr>
              </thead>
              <tbody>
                {datasets.map((ds) => (
                  <tr key={ds.id}>
                    <td>{ds.name}</td>
                    <td className="mono">{ds.version}</td>
                    <td>
                      <span
                        className={
                          ds.data_origin === "demo" ? "status-pill status-warning" : "status-pill status-active"
                        }
                      >
                        {ds.data_origin.toUpperCase()}
                      </span>
                    </td>
                    <td>
                      <span
                        className={
                          ds.status === "ready" ? "status-pill status-active" : "status-pill status-danger"
                        }
                      >
                        {ds.status.toUpperCase()}
                      </span>
                    </td>
                    <td className="num">{ds.row_count}</td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        )}
      </article>
    </section>
  );
}
