#!/usr/bin/env node
/**
 * CUANIH Safe & Idempotent Demo Data Seeder
 *
 * Safety guarantees:
 * 1. Refuses to run when APP_ENV=production or NODE_ENV=production unless
 *    ALLOW_DEMO_SEED=true (or --allow-production-demo) is explicitly provided.
 * 2. Strictly non-destructive: never truncates, drops, or deletes existing data.
 * 3. Uses fixed deterministic IDs (prefix d0000000-... / demo-user-...) with
 *    ON CONFLICT DO NOTHING so repeated runs are 100% idempotent.
 * 4. Marks operational data with source_type='demo' / data_origin='demo' and
 *    enforces PostgreSQL RLS (app.current_tenant_id) on every tenant write.
 */

import crypto from "node:crypto";
import fs from "node:fs";
import path from "node:path";
import { createRequire } from "node:module";
import { fileURLToPath, pathToFileURL } from "node:url";

const __filename = fileURLToPath(import.meta.url);
const __dirname = path.dirname(__filename);
const ROOT_DIR = path.resolve(__dirname, "..");
const FRONTEND_DIR = path.join(ROOT_DIR, "frontend");

const DEMO_PASSWORD = process.env.DEMO_SEED_PASSWORD || "DemoCuanih!2026";

const ROLE_IDS = {
  owner: "00000000-0000-4000-8000-000000000001",
  staff: "00000000-0000-4000-8000-000000000002",
  analyst: "00000000-0000-4000-8000-000000000003",
};

const TENANTS = {
  coffee: {
    id: "d0000000-0000-4000-8000-000000000101",
    name: "Warung Kopi Nusantara (Demo)",
    industry: "food_beverage",
    currency: "IDR",
    timezone: "Asia/Jakarta",
    inventory: true,
  },
  service: {
    id: "d0000000-0000-4000-8000-000000000102",
    name: "Bengkel & Jasa Servis Kilat (Demo)",
    industry: "services",
    currency: "IDR",
    timezone: "Asia/Jakarta",
    inventory: false,
  },
  batik: {
    id: "d0000000-0000-4000-8000-000000000103",
    name: "Toko Batik & Kerajinan Jogja (Demo)",
    industry: "retail",
    currency: "IDR",
    timezone: "Asia/Jakarta",
    inventory: true,
  },
};

const USERS = [
  {
    id: "demo-user-owner-multi",
    accountId: "demo-acct-owner-multi",
    name: "Raka Pratama",
    email: "owner.multi@demo.cuanih.id",
    memberships: [
      { id: "d0000000-0000-4000-8000-000000000201", tenantId: TENANTS.coffee.id, role: "owner" },
      { id: "d0000000-0000-4000-8000-000000000202", tenantId: TENANTS.batik.id, role: "owner" },
      { id: "d0000000-0000-4000-8000-000000000203", tenantId: TENANTS.service.id, role: "analyst" },
    ],
  },
  {
    id: "demo-user-owner-coffee",
    accountId: "demo-acct-owner-coffee",
    name: "Siti Rahma",
    email: "owner.coffee@demo.cuanih.id",
    memberships: [
      { id: "d0000000-0000-4000-8000-000000000204", tenantId: TENANTS.coffee.id, role: "owner" },
    ],
  },
  {
    id: "demo-user-staff-coffee",
    accountId: "demo-acct-staff-coffee",
    name: "Budi Santoso",
    email: "staff.coffee@demo.cuanih.id",
    memberships: [
      { id: "d0000000-0000-4000-8000-000000000205", tenantId: TENANTS.coffee.id, role: "staff" },
    ],
  },
  {
    id: "demo-user-analyst-multi",
    accountId: "demo-acct-analyst-multi",
    name: "Dewi Lestari",
    email: "analyst.multi@demo.cuanih.id",
    memberships: [
      { id: "d0000000-0000-4000-8000-000000000206", tenantId: TENANTS.coffee.id, role: "analyst" },
      { id: "d0000000-0000-4000-8000-000000000207", tenantId: TENANTS.service.id, role: "analyst" },
    ],
  },
  {
    id: "demo-user-owner-service",
    accountId: "demo-acct-owner-service",
    name: "Andi Wijaya",
    email: "owner.service@demo.cuanih.id",
    memberships: [
      { id: "d0000000-0000-4000-8000-000000000208", tenantId: TENANTS.service.id, role: "owner" },
    ],
  },
  {
    id: "demo-user-new-onboarding",
    accountId: "demo-acct-new-onboarding",
    name: "Maya Putri",
    email: "newuser@demo.cuanih.id",
    memberships: [],
  },
];

function deterministicUUID(tag) {
  const hash = crypto.createHash("sha256").update(`cuanih-demo-v1:${tag}`).digest("hex");
  // Format as valid RFC 4122 v4-compatible deterministic UUID in the d000... namespace.
  return `d000${hash.slice(0, 4)}-${hash.slice(4, 8)}-4${hash.slice(8, 11)}-8${hash.slice(11, 14)}-${hash.slice(14, 26)}`;
}

function sha256Hex(content) {
  return crypto.createHash("sha256").update(content).digest("hex");
}

function daysAgoUTC(daysAgo, hourUTC = 4) {
  const d = new Date();
  d.setUTCHours(hourUTC, 15, 0, 0);
  d.setUTCDate(d.getUTCDate() - daysAgo);
  return d.toISOString();
}

function readEnvFileValue(filePath, key) {
  if (!fs.existsSync(filePath)) return "";
  const lines = fs.readFileSync(filePath, "utf8").split(/\r?\n/);
  for (const line of lines) {
    const trimmed = line.trim();
    if (!trimmed || trimmed.startsWith("#")) continue;
    const eq = trimmed.indexOf("=");
    if (eq <= 0) continue;
    const k = trimmed.slice(0, eq).trim();
    if (k === key) {
      return trimmed.slice(eq + 1).trim().replace(/^["']|["']$/g, "");
    }
  }
  return "";
}

function resolveDatabaseURL() {
  if (process.env.DATABASE_URL && process.env.DATABASE_URL.trim()) {
    return process.env.DATABASE_URL.trim();
  }
  const candidates = [
    path.join(FRONTEND_DIR, ".env.local"),
    path.join(ROOT_DIR, "backend", ".env"),
    path.join(ROOT_DIR, ".env"),
  ];
  for (const file of candidates) {
    const val = readEnvFileValue(file, "DATABASE_URL");
    if (val) return val;
  }
  return "";
}

function assertSafeEnvironment() {
  const appEnv = (process.env.APP_ENV || "").trim().toLowerCase();
  const nodeEnv = (process.env.NODE_ENV || "").trim().toLowerCase();
  const allowProd =
    process.argv.includes("--allow-production-demo") ||
    (process.env.ALLOW_DEMO_SEED || "").trim().toLowerCase() === "true";

  if ((appEnv === "production" || nodeEnv === "production") && !allowProd) {
    console.error(
      "[BLOCKED] Refusing to seed demo accounts in production environment.\n" +
        "If this is an intentional cloud demo/portfolio deployment, re-run with:\n" +
        "  ALLOW_DEMO_SEED=true node scripts/seed-demo.mjs",
    );
    process.exit(1);
  }
}

async function loadDependencies() {
  const frontendPkg = path.join(FRONTEND_DIR, "package.json");
  if (!fs.existsSync(path.join(FRONTEND_DIR, "node_modules"))) {
    console.error("[ERROR] frontend/node_modules not found. Run `npm --prefix frontend install` first.");
    process.exit(1);
  }

  const req = createRequire(frontendPkg);
  const { Pool } = req("pg");
  const passwordModPath = path.join(FRONTEND_DIR, "node_modules", "better-auth", "dist", "crypto", "password.mjs");
  const { hashPassword } = await import(pathToFileURL(passwordModPath).href);
  return { Pool, hashPassword };
}

async function withTenantTx(pool, tenantId, fn) {
  const client = await pool.connect();
  try {
    await client.query("BEGIN");
    await client.query("SELECT set_config('app.current_tenant_id', $1, true)", [tenantId]);
    const res = await fn(client);
    await client.query("COMMIT");
    return res;
  } catch (err) {
    await client.query("ROLLBACK");
    throw err;
  } finally {
    client.release();
  }
}

async function verifySchemaReady(pool) {
  const res = await pool.query(`
    SELECT table_name
    FROM information_schema.tables
    WHERE table_schema = 'public'
      AND table_name IN ('user', 'account', 'tenants', 'roles', 'memberships', 'products', 'financial_transactions', 'data_imports', 'scenarios', 'conversations', 'model_versions')
  `);
  const found = new Set(res.rows.map((r) => r.table_name));

  if (!found.has("tenants") || !found.has("model_versions")) {
    console.error(
      "[ERROR] Core CUANIH database migrations are missing.\n" +
        "Run `./scripts/migrate.ps1` (Windows) or `./scripts/migrate.sh` (Linux/macOS) first.",
    );
    process.exit(1);
  }
  if (!found.has("user") || !found.has("account")) {
    console.error(
      "[ERROR] Better Auth tables (`user`, `account`) are missing.\n" +
        "Run `cd frontend && npx @better-auth/cli migrate` first.",
    );
    process.exit(1);
  }

  const roleRes = await pool.query(`SELECT name FROM roles`);
  const roleNames = new Set(roleRes.rows.map((r) => r.name));
  if (!roleNames.has("owner") || !roleNames.has("staff") || !roleNames.has("analyst")) {
    console.error("[ERROR] Built-in roles (owner, staff, analyst) are missing. Verify migration 000002 ran cleanly.");
    process.exit(1);
  }
}

async function seedIdentity(pool, hashPassword) {
  const passwordHash = await hashPassword(DEMO_PASSWORD);
  let usersInserted = 0;
  let tenantsInserted = 0;
  let membershipsInserted = 0;

  // 1. Seed demo tenants
  for (const t of Object.values(TENANTS)) {
    const r = await pool.query(
      `INSERT INTO tenants (id, name, status, timezone, currency_code)
       VALUES ($1, $2, 'active', $3, $4)
       ON CONFLICT (id) DO NOTHING`,
      [t.id, t.name, t.timezone, t.currency],
    );
    tenantsInserted += r.rowCount || 0;

    await withTenantTx(pool, t.id, async (tx) => {
      await tx.query(
        `INSERT INTO business_profiles (id, tenant_id, industry, capabilities, settings)
         VALUES ($1, $2, $3, $4::jsonb, $5::jsonb)
         ON CONFLICT (tenant_id) DO NOTHING`,
        [
          deterministicUUID(`profile:${t.id}`),
          t.id,
          t.industry,
          JSON.stringify({ inventory: t.inventory }),
          JSON.stringify({ demo_seed: true }),
        ],
      );
    });
  }

  // 2. Seed Better Auth users & credential accounts + CUANIH memberships
  for (const u of USERS) {
    // Check if an account with this email already exists under another ID (never overwrite real users).
    const existing = await pool.query(`SELECT id FROM "user" WHERE lower(email) = lower($1) LIMIT 1`, [u.email]);
    let effectiveUserId = u.id;

    if (existing.rowCount === 0) {
      const insUser = await pool.query(
        `INSERT INTO "user" (id, name, email, "emailVerified", "createdAt", "updatedAt")
         VALUES ($1, $2, $3, TRUE, NOW(), NOW())
         ON CONFLICT (id) DO NOTHING`,
        [u.id, u.name, u.email],
      );
      usersInserted += insUser.rowCount || 0;

      await pool.query(
        `INSERT INTO "account" (id, "accountId", "providerId", "userId", password, "createdAt", "updatedAt")
         VALUES ($1, $2, 'credential', $2, $3, NOW(), NOW())
         ON CONFLICT (id) DO NOTHING`,
        [u.accountId, u.id, passwordHash],
      );
    } else {
      effectiveUserId = existing.rows[0].id;
    }

    for (const m of u.memberships) {
      const insMem = await pool.query(
        `INSERT INTO memberships (id, tenant_id, user_id, role_id, status)
         VALUES ($1, $2, $3, $4, 'active')
         ON CONFLICT (tenant_id, user_id) DO NOTHING`,
        [m.id, m.tenantId, effectiveUserId, ROLE_IDS[m.role]],
      );
      membershipsInserted += insMem.rowCount || 0;
    }
  }

  return { tenantsInserted, usersInserted, membershipsInserted };
}

async function seedCoffeeTenant(pool) {
  const tid = TENANTS.coffee.id;
  const actor = "demo-user-owner-coffee";

  const products = [
    { key: "p1", name: "Kopi Susu Gula Aren 250ml", kind: "product", category: "Signature Drinks", sku: "KPN-001", unit: "cup", price: "24000.0000", status: "active" },
    { key: "p2", name: "Americano Arabika Gayo", kind: "product", category: "Espresso Bar", sku: "KPN-002", unit: "cup", price: "20000.0000", status: "active" },
    { key: "p3", name: "Matcha Oat Latte", kind: "product", category: "Non-Coffee", sku: "KPN-003", unit: "cup", price: "28000.0000", status: "active" },
    { key: "p4", name: "Biji Kopi Arabika Gayo 250g", kind: "product", category: "Roasted Beans", sku: "KPN-004", unit: "bag", price: "78000.0000", status: "active" },
    { key: "p5", name: "Biji Kopi Robusta Temanggung 250g", kind: "product", category: "Roasted Beans", sku: "KPN-005", unit: "bag", price: "52000.0000", status: "active" },
    { key: "p6", name: "Croissant Butter Hangat", kind: "product", category: "Pastry", sku: "KPN-006", unit: "pcs", price: "22000.0000", status: "active" },
    { key: "p7", name: "Pisang Goreng Madu Crispy", kind: "product", category: "Snacks", sku: "KPN-007", unit: "porsi", price: "18000.0000", status: "active" },
    { key: "p8", name: "Cold Brew Bottle 1 Liter", kind: "product", category: "Bottled", sku: "KPN-008", unit: "bottle", price: "68000.0000", status: "active" },
    { key: "p9", name: "Paket Coffee Break Kantor (25 Cup)", kind: "service", category: "Catering", sku: "KPN-SRV-01", unit: "paket", price: "450000.0000", status: "active" },
    { key: "p10", name: "Es Kopi Durian Musiman (Arsip)", kind: "product", category: "Seasonal", sku: "KPN-OLD-10", unit: "cup", price: "30000.0000", status: "archived" },
  ];

  const customers = [
    { key: "c1", name: "Walk-in Pelanggan Harian", contact: "counter@walkin.local", status: "active" },
    { key: "c2", name: "PT Karya Digital Mandiri", contact: "procurement@karyadigital.id", status: "active" },
    { key: "c3", name: "Komunitas Sepeda Menteng", contact: "0812-8800-1122", status: "active" },
    { key: "c4", name: "Studio Desain Aksara", contact: "halo@studioaksara.id", status: "active" },
    { key: "c5", name: "Kantin Kampus Lama (Arsip)", contact: "0813-0000-9911", status: "archived" },
  ];

  const suppliers = [
    { key: "s1", name: "CV Roastery Gayo Sejahtera", contact: "order@roasterygayo.id", status: "active" },
    { key: "s2", name: "Distributor Susu & Dairy Nusantara", contact: "0811-2233-4455", status: "active" },
    { key: "s3", name: "Toko Kemasan Ramah Lingkungan", contact: "sales@kemasaneco.id", status: "active" },
  ];

  const accounts = [
    { key: "a1", name: "Kas Kasir Utama", type: "cash", opening: "4500000.0000" },
    { key: "a2", name: "Bank BCA Operasional", type: "bank", opening: "18500000.0000" },
    { key: "a3", name: "Dompet QRIS & GoPay", type: "ewallet", opening: "3200000.0000" },
  ];

  const categories = [
    { key: "cat_inc_drink", name: "Penjualan Kopi & Minuman", type: "income" },
    { key: "cat_inc_beans", name: "Penjualan Biji & Catering", type: "income" },
    { key: "cat_exp_cogs", name: "Pembelian Bahan Baku", type: "expense" },
    { key: "cat_exp_ops", name: "Listrik, Air & Operasional", type: "expense" },
    { key: "cat_exp_staff", name: "Gaji & Shift Barista", type: "expense" },
  ];

  await withTenantTx(pool, tid, async (tx) => {
    for (const p of products) {
      await tx.query(
        `INSERT INTO products (id, tenant_id, name, kind, category, sku, unit_of_measure, default_price, status)
         VALUES ($1, $2, $3, $4, $5, $6, $7, $8::numeric, $9)
         ON CONFLICT DO NOTHING`,
        [deterministicUUID(`coffee:${p.key}`), tid, p.name, p.kind, p.category, p.sku, p.unit, p.price, p.status],
      );
    }

    for (const c of customers) {
      await tx.query(
        `INSERT INTO customers (id, tenant_id, display_name, contact_info, status)
         VALUES ($1, $2, $3, $4, $5)
         ON CONFLICT DO NOTHING`,
        [deterministicUUID(`coffee:${c.key}`), tid, c.name, c.contact, c.status],
      );
    }

    for (const s of suppliers) {
      await tx.query(
        `INSERT INTO suppliers (id, tenant_id, display_name, contact_info, status)
         VALUES ($1, $2, $3, $4, $5)
         ON CONFLICT DO NOTHING`,
        [deterministicUUID(`coffee:${s.key}`), tid, s.name, s.contact, s.status],
      );
    }

    for (const a of accounts) {
      await tx.query(
        `INSERT INTO financial_accounts (id, tenant_id, name, account_type, currency_code, opening_balance, status)
         VALUES ($1, $2, $3, $4, 'IDR', $5::numeric, 'active')
         ON CONFLICT DO NOTHING`,
        [deterministicUUID(`coffee:${a.key}`), tid, a.name, a.type, a.opening],
      );
    }

    for (const cat of categories) {
      await tx.query(
        `INSERT INTO financial_categories (id, tenant_id, name, category_type, status)
         VALUES ($1, $2, $3, $4, 'active')
         ON CONFLICT DO NOTHING`,
        [deterministicUUID(`coffee:${cat.key}`), tid, cat.name, cat.type],
      );
    }

    // 28 days of realistic daily sales + financial inflows/outflows ending today (so charts, forecasts, and anomalies work immediately).
    const dailyQtyPattern = [
      18, 22, 19, 25, 31, 36, 28,
      20, 23, 21, 26, 33, 39, 30,
      21, 24, 22, 27, 35, 42, 32,
      23, 25, 24, 29, 38, 44, 34,
    ];

    for (let i = 0; i < 28; i++) {
      const daysAgo = 27 - i;
      const occurredAt = daysAgoUTC(daysAgo, 5);
      const qtyKopi = dailyQtyPattern[i];
      const qtyPastry = Math.max(4, Math.round(qtyKopi * 0.45));
      const line1Total = qtyKopi * 24000;
      const line2Total = qtyPastry * 22000;
      const saleTotal = line1Total + line2Total;
      const saleId = deterministicUUID(`coffee:sale:${i}`);
      const custKey = i % 5 === 0 ? "c2" : i % 3 === 0 ? "c3" : "c1";

      const insSale = await tx.query(
        `INSERT INTO sales (id, tenant_id, customer_id, status, occurred_at, source_type, idempotency_key, total_amount, currency_code, created_by)
         VALUES ($1, $2, $3, 'completed', $4, 'demo', $5, $6::numeric, 'IDR', $7)
         ON CONFLICT DO NOTHING`,
        [saleId, tid, deterministicUUID(`coffee:${custKey}`), occurredAt, `demo-coffee-sale-${i}`, `${saleTotal}.0000`, actor],
      );

      if ((insSale.rowCount || 0) > 0) {
        await tx.query(
          `INSERT INTO sale_items (id, tenant_id, sale_id, product_id, quantity, unit_price, discount, line_total)
           VALUES
             ($1, $2, $3, $4, $5::numeric, 24000.0000, 0, $6::numeric),
             ($7, $2, $3, $8, $9::numeric, 22000.0000, 0, $10::numeric)
           ON CONFLICT DO NOTHING`,
          [
            deterministicUUID(`coffee:saleitem1:${i}`),
            tid,
            saleId,
            deterministicUUID("coffee:p1"),
            `${qtyKopi}.0000`,
            `${line1Total}.0000`,
            deterministicUUID(`coffee:saleitem2:${i}`),
            deterministicUUID("coffee:p6"),
            `${qtyPastry}.0000`,
            `${line2Total}.0000`,
          ],
        );
      }

      // Daily income transaction matching sales (splits between Cash & QRIS)
      const accKey = i % 2 === 0 ? "a1" : "a3";
      await tx.query(
        `INSERT INTO financial_transactions (
           id, tenant_id, account_id, category_id, direction, amount, currency_code,
           occurred_at, source_type, reference_id, description, idempotency_key, created_by
         ) VALUES ($1, $2, $3, $4, 'income', $5::numeric, 'IDR', $6, 'demo', $7, $8, $9, $10)
         ON CONFLICT DO NOTHING`,
        [
          deterministicUUID(`coffee:tx-inc:${i}`),
          tid,
          deterministicUUID(`coffee:${accKey}`),
          deterministicUUID("coffee:cat_inc_drink"),
          `${saleTotal}.0000`,
          occurredAt,
          `DEMO-SALE-D${String(i + 1).padStart(2, "0")}`,
          `Setoran penjualan harian hari ke-${i + 1} (Demo)`,
          `demo-coffee-tx-inc-${i}`,
          actor,
        ],
      );

      // Periodic operating expense every 2 days + 1 high outlier on day 22 to exercise Anomaly Screening
      if (i % 2 === 1) {
        const isOutlier = i === 21;
        const expAmount = isOutlier ? 4850000 : 320000 + (i % 5) * 45000;
        const expCat = isOutlier ? "cat_exp_ops" : i % 4 === 1 ? "cat_exp_cogs" : "cat_exp_staff";
        const expDesc = isOutlier
          ? "Perbaikan darurat mesin espresso & kalibrasi boiler (Demo outlier)"
          : i % 4 === 1
            ? "Restok susu segar, gula aren & gelas cup (Demo)"
            : "Biaya operasional shift & utilitas harian (Demo)";

        await tx.query(
          `INSERT INTO financial_transactions (
             id, tenant_id, account_id, category_id, direction, amount, currency_code,
             occurred_at, source_type, reference_id, description, idempotency_key, created_by
           ) VALUES ($1, $2, $3, $4, 'expense', $5::numeric, 'IDR', $6, 'demo', $7, $8, $9, $10)
           ON CONFLICT DO NOTHING`,
          [
            deterministicUUID(`coffee:tx-exp:${i}`),
            tid,
            deterministicUUID("coffee:a2"),
            deterministicUUID(`coffee:${expCat}`),
            `${expAmount}.0000`,
            daysAgoUTC(daysAgo, 9),
            `DEMO-EXP-D${String(i + 1).padStart(2, "0")}`,
            expDesc,
            `demo-coffee-tx-exp-${i}`,
            actor,
          ],
        );
      }
    }

    // Supplier purchases (4 completed purchases)
    const purchases = [
      { idx: 1, daysAgo: 24, supplier: "s1", product: "p4", qty: 40, unitCost: 48000 },
      { idx: 2, daysAgo: 17, supplier: "s2", product: "p1", qty: 180, unitCost: 9500 },
      { idx: 3, daysAgo: 10, supplier: "s1", product: "p5", qty: 35, unitCost: 31000 },
      { idx: 4, daysAgo: 4, supplier: "s3", product: "p8", qty: 25, unitCost: 39000 },
    ];
    for (const pu of purchases) {
      const pid = deterministicUUID(`coffee:purch:${pu.idx}`);
      const total = pu.qty * pu.unitCost;
      const insPu = await tx.query(
        `INSERT INTO purchases (id, tenant_id, supplier_id, status, occurred_at, source_type, idempotency_key, total_amount, currency_code, created_by)
         VALUES ($1, $2, $3, 'completed', $4, 'demo', $5, $6::numeric, 'IDR', $7)
         ON CONFLICT DO NOTHING`,
        [pid, tid, deterministicUUID(`coffee:${pu.supplier}`), daysAgoUTC(pu.daysAgo, 3), `demo-coffee-po-${pu.idx}`, `${total}.0000`, actor],
      );
      if ((insPu.rowCount || 0) > 0) {
        await tx.query(
          `INSERT INTO purchase_items (id, tenant_id, purchase_id, product_id, quantity, unit_cost, line_total)
           VALUES ($1, $2, $3, $4, $5::numeric, $6::numeric, $7::numeric)
           ON CONFLICT DO NOTHING`,
          [deterministicUUID(`coffee:purchitem:${pu.idx}`), tid, pid, deterministicUUID(`coffee:${pu.product}`), `${pu.qty}.0000`, `${pu.unitCost}.0000`, `${total}.0000`],
        );
      }
    }

    // Stock movements (including low remaining stock on p4 to trigger stockout-risk alerts)
    const movements = [
      { key: "m1", prod: "p1", type: "in", delta: "220.0000", daysAgo: 20, src: "purchase", ref: "DEMO-PO-001" },
      { key: "m2", prod: "p1", type: "out", delta: "-145.0000", daysAgo: 6, src: "sale", ref: "DEMO-SALES-W2" },
      { key: "m3", prod: "p4", type: "in", delta: "40.0000", daysAgo: 24, src: "purchase", ref: "DEMO-PO-002" },
      { key: "m4", prod: "p4", type: "out", delta: "-34.0000", daysAgo: 3, src: "sale", ref: "DEMO-SALES-BEANS" },
      { key: "m5", prod: "p5", type: "in", delta: "35.0000", daysAgo: 10, src: "purchase", ref: "DEMO-PO-003" },
      { key: "m6", prod: "p5", type: "out", delta: "-12.0000", daysAgo: 2, src: "sale", ref: "DEMO-SALES-ROBUSTA" },
      { key: "m7", prod: "p8", type: "in", delta: "25.0000", daysAgo: 4, src: "purchase", ref: "DEMO-PO-004" },
      { key: "m8", prod: "p6", type: "adjustment", delta: "18.0000", daysAgo: 1, src: "adjustment", ref: "DEMO-OPNAME-01" },
    ];
    for (const m of movements) {
      await tx.query(
        `INSERT INTO stock_movements (id, tenant_id, product_id, movement_type, quantity_delta, occurred_at, source_type, reference_id, created_by)
         VALUES ($1, $2, $3, $4, $5::numeric, $6, $7, $8, $9)
         ON CONFLICT (id) DO NOTHING`,
        [deterministicUUID(`coffee:${m.key}`), tid, deterministicUUID(`coffee:${m.prod}`), m.type, m.delta, daysAgoUTC(m.daysAgo, 6), m.src, m.ref, actor],
      );
    }

    // Seed Data Imports (1 clean completed + 1 completed_with_errors with row-level errors) & Versioned Datasets
    const impCleanId = deterministicUUID("coffee:import:clean");
    const impErrId = deterministicUUID("coffee:import:with-errors");
    await tx.query(
      `INSERT INTO data_imports (id, tenant_id, entity_type, source_name, source_type, content_sha256, idempotency_key, status, total_rows, valid_rows, error_rows, validation_summary, imported_by, imported_at)
       VALUES
         ($1, $2, 'products', 'katalog_warung_kopi_demo.csv', 'demo', $3, 'demo-imp-clean-01', 'completed', 10, 10, 0, '{"duplicate_rows":0,"missing_required_fields":0}'::jsonb, $4, $5),
         ($6, $2, 'financial_transactions', 'mutasi_kas_bulanan_demo.csv', 'demo', $7, 'demo-imp-err-02', 'completed_with_errors', 20, 18, 2, '{"duplicate_rows":1,"invalid_decimal_rows":1}'::jsonb, $4, $8)
       ON CONFLICT DO NOTHING`,
      [
        impCleanId,
        tid,
        sha256Hex("coffee-demo-import-clean-v1"),
        actor,
        daysAgoUTC(12, 4),
        impErrId,
        sha256Hex("coffee-demo-import-errors-v1"),
        daysAgoUTC(5, 7),
      ],
    );

    await tx.query(
      `INSERT INTO import_row_errors (id, tenant_id, import_id, row_number, error_code, field_name, message, raw_excerpt)
       VALUES
         ($1, $2, $3, 7, 'INVALID_DECIMAL', 'amount', 'Amount must be a positive decimal without currency symbols', '{"row":7,"amount":"Rp 45.000"}'::jsonb),
         ($4, $2, $3, 14, 'MISSING_REQUIRED_FIELD', 'category', 'Category name is required for financial transaction rows', '{"row":14,"description":"Beli es batu"}'::jsonb)
       ON CONFLICT (id) DO NOTHING`,
      [deterministicUUID("coffee:imperr:1"), tid, impErrId, deterministicUUID("coffee:imperr:2")],
    );

    await tx.query(
      `INSERT INTO datasets (id, tenant_id, name, version, dataset_kind, data_origin, status, row_count, provenance, quality_report, created_by, created_at)
       VALUES
         ($1, $2, 'Daily Coffee Demand Series (Demo)', 'v1.0.0', 'commerce_demand', 'demo', 'eligible', 28, '{"source":"demo_seed","window_days":28}'::jsonb, '{"missing_ratio":0,"leakage_checked":true,"ready_for_forecast":true}'::jsonb, $3, $4),
         ($5, $2, 'Cashflow Ledger Reconciliation Series (Demo)', 'v1.0.0', 'finance_cashflow', 'demo', 'eligible', 42, '{"source":"demo_seed","currency":"IDR"}'::jsonb, '{"missing_ratio":0,"outlier_count":1,"ready_for_forecast":true}'::jsonb, $3, $6)
       ON CONFLICT DO NOTHING`,
      [deterministicUUID("coffee:ds:demand"), tid, actor, daysAgoUTC(3, 5), deterministicUUID("coffee:ds:cashflow"), daysAgoUTC(2, 5)],
    );

    // Seed Decision Intelligence Scenarios (Pending Approval, Approved, and Infeasible)
    const sc1 = deterministicUUID("coffee:scenario:ramadan-restock");
    const sc2 = deterministicUUID("coffee:scenario:price-review");
    const sc3 = deterministicUUID("coffee:scenario:stress-infeasible");

    await tx.query(
      `INSERT INTO scenarios (id, tenant_id, name, scenario_type, objective, assumptions, constraints, approval_status, approved_by, approved_at, approval_note, created_by, created_at)
       VALUES
         ($1, $2, 'Restok Biji Gayo & Promo Akhir Pekan (Demo)', 'restock_optimization', 'Maintain 14-day safety stock for Kopi Susu & Gayo Beans without exceeding IDR 6,000,000 restock cap', '{"demand_uplift_pct":18,"lead_time_days":4}'::jsonb, '{"max_restock_budget_idr":6000000,"min_cash_buffer_idr":10000000}'::jsonb, 'pending_approval', NULL, NULL, '', 'demo-user-analyst-multi', $3),
         ($4, $2, 'Evaluasi Margin Menu Signature +5% (Demo)', 'pricing_margin', 'Improve gross margin on top-selling beverages while keeping volume drop below 4%', '{"price_change_pct":5,"expected_elasticity":-0.45}'::jsonb, '{"min_gross_margin_pct":52}'::jsonb, 'approved', $5, $6, 'Disetujui owner untuk uji coba cabang utama minggu depan.', 'demo-user-analyst-multi', $7),
         ($8, $2, 'Stress Test Belanja Bahan Massal 3 Bulan (Demo)', 'cashflow_stress', 'Test upfront 90-day green bean purchase discount against operating cash floor', '{"upfront_purchase_idr":25000000,"discount_pct":12}'::jsonb, '{"min_cash_buffer_idr":10000000}'::jsonb, 'pending_approval', NULL, NULL, '', 'demo-user-analyst-multi', $9)
       ON CONFLICT (id) DO NOTHING`,
      [sc1, tid, daysAgoUTC(2, 4), sc2, actor, daysAgoUTC(4, 8), daysAgoUTC(6, 5), sc3, daysAgoUTC(1, 6)],
    );

    await tx.query(
      `INSERT INTO scenario_results (id, tenant_id, scenario_id, status, summary, recommendations, infeasibility_reasons, autonomous_execution_blocked)
       VALUES
         ($1, $2, $3, 'feasible', '{"projected_restock_cost_idr":"4680000.00","projected_net_margin_gain_idr":"1920000.00","projected_ending_cash_idr":"19820000.00"}'::jsonb, '["Order 30 bags Arabika Gayo from CV Roastery Gayo Sejahtera","Keep 10M IDR minimum cash reserve intact"]'::jsonb, '[]'::jsonb, TRUE),
         ($4, $2, $5, 'feasible', '{"projected_monthly_revenue_delta_pct":"+3.8%","projected_gross_margin_pct":"56.4%"}'::jsonb, '["Adjust Kopi Susu Gula Aren from IDR 24,000 to IDR 25,000","Bundle Croissant + Americano at IDR 39,000"]'::jsonb, '[]'::jsonb, TRUE),
         ($6, $2, $7, 'infeasible', '{"required_cash_idr":"25000000.00","available_above_floor_idr":"16200000.00"}'::jsonb, '["Split bulk order into two 45-day deliveries to stay above the IDR 10,000,000 safety buffer"]'::jsonb, '["Upfront purchase exceeds available cash above minimum IDR 10,000,000 operating buffer by IDR 8,800,000"]'::jsonb, TRUE)
       ON CONFLICT (id) DO NOTHING`,
      [
        deterministicUUID("coffee:scres:1"), tid, sc1,
        deterministicUUID("coffee:scres:2"), sc2,
        deterministicUUID("coffee:scres:3"), sc3,
      ],
    );

    // Seed ModelOps Experiments, Model, Version Registry (v1.0.0 archived + v1.1.0 production with rollback target), & Predictions
    const exp1 = deterministicUUID("coffee:exp:1");
    const exp2 = deterministicUUID("coffee:exp:2");
    const modelDemand = deterministicUUID("coffee:model:demand");
    const ver1 = deterministicUUID("coffee:modelver:1");
    const ver2 = deterministicUUID("coffee:modelver:2");

    await tx.query(
      `INSERT INTO experiments (id, tenant_id, name, use_case, dataset_ref, feature_schema, hyperparameters, baseline_metrics, candidate_metrics, data_quality_ok, leakage_checked, status, created_by, created_at)
       VALUES
         ($1, $2, 'coffee_demand_moving_avg_v1', 'demand_forecast', 'Daily Coffee Demand Series (Demo)@v1.0.0', '["day_of_week","rolling_7d_qty","is_weekend"]'::jsonb, '{"window":7,"alpha":0.3}'::jsonb, '{"mae":4.9,"mape_pct":17.8}'::jsonb, '{"mae":3.8,"mape_pct":13.4}'::jsonb, TRUE, TRUE, 'completed', 'demo-user-analyst-multi', $3),
         ($4, $2, 'coffee_demand_seasonal_ewma_v1_1', 'demand_forecast', 'Daily Coffee Demand Series (Demo)@v1.0.0', '["day_of_week","rolling_7d_qty","is_weekend","promo_flag"]'::jsonb, '{"window":7,"alpha":0.42,"weekend_boost":1.28}'::jsonb, '{"mae":4.9,"mape_pct":17.8}'::jsonb, '{"mae":2.9,"mape_pct":10.1}'::jsonb, TRUE, TRUE, 'completed', 'demo-user-analyst-multi', $5)
       ON CONFLICT (id) DO NOTHING`,
      [exp1, tid, daysAgoUTC(9, 4), exp2, daysAgoUTC(3, 4)],
    );

    await tx.query(
      `INSERT INTO models (id, tenant_id, name, use_case, description, created_by, created_at)
       VALUES ($1, $2, 'warung-kopi-demand-forecaster', 'demand_forecast', 'Demo 7-day beverage and bean demand forecaster evaluated chronologically against 7-day naive baseline.', $3, $4)
       ON CONFLICT DO NOTHING`,
      [modelDemand, tid, actor, daysAgoUTC(9, 4)],
    );

    await tx.query(
      `INSERT INTO model_versions (id, tenant_id, model_id, experiment_id, version, lifecycle_status, dataset_ref, evaluation_summary, promotion_policy_passed, promoted_by, promoted_at, rollback_target_version_id, created_at)
       VALUES
         ($1, $2, $3, $4, 'v1.0.0', 'archived', 'Daily Coffee Demand Series (Demo)@v1.0.0', '{"mae":3.8,"beats_baseline":true,"demo_seed":true}'::jsonb, TRUE, $5, $6, NULL, $6),
         ($7, $2, $3, $8, 'v1.1.0', 'production', 'Daily Coffee Demand Series (Demo)@v1.0.0', '{"mae":2.9,"beats_baseline":true,"demo_seed":true}'::jsonb, TRUE, $5, $9, $1, $9)
       ON CONFLICT DO NOTHING`,
      [ver1, tid, modelDemand, exp1, actor, daysAgoUTC(8, 5), ver2, exp2, daysAgoUTC(2, 5)],
    );

    await tx.query(
      `INSERT INTO predictions (id, tenant_id, model_version_id, entity_ref, input_ref, prediction_payload, confidence_summary, predicted_at)
       VALUES ($1, $2, $3, 'product:KPN-001', 'window:last_28d', '{"horizon_days":7,"forecast_total_units":228,"daily_avg_units":32.6,"label":"FORECAST_DEMO"}'::jsonb, '{"level":"medium","interval_low":204,"interval_high":252}'::jsonb, $4)
       ON CONFLICT (id) DO NOTHING`,
      [deterministicUUID("coffee:pred:1"), tid, ver2, daysAgoUTC(1, 5)],
    );

    // Seed AI Business Analyst Conversation + Cited Message + Tool Execution Audit
    const convId = deterministicUUID("coffee:conv:1");
    const msgUserId = deterministicUUID("coffee:msg:1");
    const msgAsstId = deterministicUUID("coffee:msg:2");

    await tx.query(
      `INSERT INTO conversations (id, tenant_id, user_id, title, status, created_at, updated_at)
       VALUES ($1, $2, $3, 'Ringkasan Arus Kas & Stok Biji Kopi (Demo)', 'active', $4, $4)
       ON CONFLICT (id) DO NOTHING`,
      [convId, tid, actor, daysAgoUTC(1, 7)],
    );

    await tx.query(
      `INSERT INTO messages (id, tenant_id, conversation_id, role, content, citations, model_provider, model_name, created_at)
       VALUES
         ($1, $2, $3, 'user', 'Ringkas kondisi arus kas bulan ini dan apakah ada pengeluaran tidak biasa?', '[]'::jsonb, 'deterministic_fallback', '', $4),
         ($5, $2, $3, 'assistant', 'Berdasarkan buku kas Warung Kopi Nusantara (Demo), arus kas bersih tetap positif dan seluruh 3 akun (Kas Kasir Utama, Bank BCA Operasional, Dompet QRIS & GoPay) telah terekonsiliasi seimbang. Terdapat 1 transaksi pengeluaran tinggi sebesar IDR 4.850.000 untuk perbaikan darurat mesin espresso yang direkomendasikan ditinjau di tab ML Insights, serta stok Biji Kopi Arabika Gayo tersisa rendah (6 bag) sehingga layak diprioritaskan pada rencana restok.', '[{"source":"finance.cashflow_summary","label":"DEMO","verified_by":"go_core_api"}]'::jsonb, 'deterministic_fallback', 'cuanih-grounded-summary', $6)
       ON CONFLICT (id) DO NOTHING`,
      [msgUserId, tid, convId, daysAgoUTC(1, 7), msgAsstId, daysAgoUTC(1, 7)],
    );

    await tx.query(
      `INSERT INTO tool_executions (id, tenant_id, conversation_id, message_id, actor_user_id, tool_name, input_payload, output_summary, status, duration_ms, created_at)
       VALUES ($1, $2, $3, $4, $5, 'get_cashflow_summary', '{"currency":"IDR","scope":"current_month"}'::jsonb, '{"reconciled":true,"accounts_checked":3}'::jsonb, 'succeeded', 18, $6)
       ON CONFLICT (id) DO NOTHING`,
      [deterministicUUID("coffee:tool:1"), tid, convId, msgAsstId, actor, daysAgoUTC(1, 7)],
    );
  });
}

async function seedServiceTenant(pool) {
  const tid = TENANTS.service.id;
  const actor = "demo-user-owner-service";

  const services = [
    { key: "p1", name: "Servis Rutin & Ganti Oli Motor", kind: "service", category: "Maintenance", sku: "SRV-001", unit: "paket", price: "135000.0000" },
    { key: "p2", name: "Tune-Up Injeksi & Bersih Throttle", kind: "service", category: "Engine Care", sku: "SRV-002", unit: "paket", price: "185000.0000" },
    { key: "p3", name: "Servis Rem Depan & Belakang", kind: "service", category: "Safety", sku: "SRV-003", unit: "paket", price: "95000.0000" },
    { key: "p4", name: "Cek Kelistrikan & Aki", kind: "service", category: "Electrical", sku: "SRV-004", unit: "sesi", price: "65000.0000" },
    { key: "p5", name: "Cuci Steam & Wax Detailing", kind: "service", category: "Detailing", sku: "SRV-005", unit: "paket", price: "75000.0000" },
  ];

  await withTenantTx(pool, tid, async (tx) => {
    for (const p of services) {
      await tx.query(
        `INSERT INTO products (id, tenant_id, name, kind, category, sku, unit_of_measure, default_price, status)
         VALUES ($1, $2, $3, $4, $5, $6, $7, $8::numeric, 'active')
         ON CONFLICT DO NOTHING`,
        [deterministicUUID(`srv:${p.key}`), tid, p.name, p.kind, p.category, p.sku, p.unit, p.price],
      );
    }

    await tx.query(
      `INSERT INTO customers (id, tenant_id, display_name, contact_info, status)
       VALUES
         ($1, $2, 'Pelanggan Servis Harian', 'counter@bengkel.local', 'active'),
         ($3, $2, 'Armada Kurir Cepat Jakarta', 'fleet@kurircepat.id', 'active')
       ON CONFLICT DO NOTHING`,
      [deterministicUUID("srv:c1"), tid, deterministicUUID("srv:c2")],
    );

    await tx.query(
      `INSERT INTO suppliers (id, tenant_id, display_name, contact_info, status)
       VALUES ($1, $2, 'PT Pelumas & Suku Cadang Prima', 'distribusi@pelumasprima.id', 'active')
       ON CONFLICT DO NOTHING`,
      [deterministicUUID("srv:s1"), tid],
    );

    await tx.query(
      `INSERT INTO financial_accounts (id, tenant_id, name, account_type, currency_code, opening_balance, status)
       VALUES
         ($1, $2, 'Kas Tunai Bengkel', 'cash', 'IDR', 3500000.0000, 'active'),
         ($3, $2, 'Bank Mandiri Bisnis', 'bank', 'IDR', 12000000.0000, 'active')
       ON CONFLICT DO NOTHING`,
      [deterministicUUID("srv:a1"), tid, deterministicUUID("srv:a2")],
    );

    await tx.query(
      `INSERT INTO financial_categories (id, tenant_id, name, category_type, status)
       VALUES
         ($1, $2, 'Pendapatan Jasa Servis', 'income', 'active'),
         ($3, $2, 'Belanja Suku Cadang & Oli', 'expense', 'active'),
         ($4, $2, 'Sewa Bengkel & Upah Mekanik', 'expense', 'active')
       ON CONFLICT DO NOTHING`,
      [deterministicUUID("srv:cat_inc"), tid, deterministicUUID("srv:cat_exp1"), deterministicUUID("srv:cat_exp2")],
    );

    for (let i = 0; i < 14; i++) {
      const daysAgo = 13 - i;
      const occurredAt = daysAgoUTC(daysAgo, 6);
      const qty = 3 + (i % 4);
      const total = qty * 135000;
      const saleId = deterministicUUID(`srv:sale:${i}`);

      const insSale = await tx.query(
        `INSERT INTO sales (id, tenant_id, customer_id, status, occurred_at, source_type, idempotency_key, total_amount, currency_code, created_by)
         VALUES ($1, $2, $3, 'completed', $4, 'demo', $5, $6::numeric, 'IDR', $7)
         ON CONFLICT DO NOTHING`,
        [saleId, tid, deterministicUUID(i % 2 === 0 ? "srv:c1" : "srv:c2"), occurredAt, `demo-srv-sale-${i}`, `${total}.0000`, actor],
      );
      if ((insSale.rowCount || 0) > 0) {
        await tx.query(
          `INSERT INTO sale_items (id, tenant_id, sale_id, product_id, quantity, unit_price, discount, line_total)
           VALUES ($1, $2, $3, $4, $5::numeric, 135000.0000, 0, $6::numeric)
           ON CONFLICT DO NOTHING`,
          [deterministicUUID(`srv:saleitem:${i}`), tid, saleId, deterministicUUID("srv:p1"), `${qty}.0000`, `${total}.0000`],
        );
      }

      await tx.query(
        `INSERT INTO financial_transactions (
           id, tenant_id, account_id, category_id, direction, amount, currency_code,
           occurred_at, source_type, reference_id, description, idempotency_key, created_by
         ) VALUES ($1, $2, $3, $4, 'income', $5::numeric, 'IDR', $6, 'demo', $7, $8, $9, $10)
         ON CONFLICT DO NOTHING`,
        [
          deterministicUUID(`srv:tx-inc:${i}`),
          tid,
          deterministicUUID(i % 2 === 0 ? "srv:a1" : "srv:a2"),
          deterministicUUID("srv:cat_inc"),
          `${total}.0000`,
          occurredAt,
          `DEMO-SRV-${String(i + 1).padStart(2, "0")}`,
          `Pendapatan jasa servis harian ke-${i + 1} (Demo)`,
          `demo-srv-tx-inc-${i}`,
          actor,
        ],
      );

      if (i % 3 === 0) {
        await tx.query(
          `INSERT INTO financial_transactions (
             id, tenant_id, account_id, category_id, direction, amount, currency_code,
             occurred_at, source_type, reference_id, description, idempotency_key, created_by
           ) VALUES ($1, $2, $3, $4, 'expense', 260000.0000, 'IDR', $5, 'demo', $6, $7, $8, $9)
           ON CONFLICT DO NOTHING`,
          [
            deterministicUUID(`srv:tx-exp:${i}`),
            tid,
            deterministicUUID("srv:a2"),
            deterministicUUID("srv:cat_exp1"),
            daysAgoUTC(daysAgo, 9),
            `DEMO-SRV-EXP-${i}`,
            "Pembelian oli sintetis & kampas rem (Demo)",
            `demo-srv-tx-exp-${i}`,
            actor,
          ],
        );
      }
    }
  });
}

async function seedBatikTenant(pool) {
  const tid = TENANTS.batik.id;
  const actor = "demo-user-owner-multi";

  const products = [
    { key: "p1", name: "Kemeja Batik Parang Tulis (L)", kind: "product", category: "Apparel", sku: "BTK-001", unit: "pcs", price: "340000.0000" },
    { key: "p2", name: "Kain Batik Cap Kawung 2m", kind: "product", category: "Fabrics", sku: "BTK-002", unit: "lembar", price: "165000.0000" },
    { key: "p3", name: "Selendang Batik Sutra Alam", kind: "product", category: "Accessories", sku: "BTK-003", unit: "pcs", price: "225000.0000" },
    { key: "p4", name: "Tas Tote Tenun Kombinasi Batik", kind: "product", category: "Crafts", sku: "BTK-004", unit: "pcs", price: "145000.0000" },
  ];

  await withTenantTx(pool, tid, async (tx) => {
    for (const p of products) {
      await tx.query(
        `INSERT INTO products (id, tenant_id, name, kind, category, sku, unit_of_measure, default_price, status)
         VALUES ($1, $2, $3, $4, $5, $6, $7, $8::numeric, 'active')
         ON CONFLICT DO NOTHING`,
        [deterministicUUID(`btk:${p.key}`), tid, p.name, p.kind, p.category, p.sku, p.unit, p.price],
      );
    }

    await tx.query(
      `INSERT INTO customers (id, tenant_id, display_name, contact_info, status)
       VALUES
         ($1, $2, 'Galeri Wisata Malioboro', 'buyer@galerimalioboro.id', 'active'),
         ($3, $2, 'Butik Nusantara Jakarta', 'order@butiknusantara.id', 'active')
       ON CONFLICT DO NOTHING`,
      [deterministicUUID("btk:c1"), tid, deterministicUUID("btk:c2")],
    );

    await tx.query(
      `INSERT INTO suppliers (id, tenant_id, display_name, contact_info, status)
       VALUES ($1, $2, 'Paguyuban Pengrajin Batik Imogiri', 'pengrajin@imogiri.id', 'active')
       ON CONFLICT DO NOTHING`,
      [deterministicUUID("btk:s1"), tid],
    );

    await tx.query(
      `INSERT INTO financial_accounts (id, tenant_id, name, account_type, currency_code, opening_balance, status)
       VALUES
         ($1, $2, 'Kas Galeri Batik', 'cash', 'IDR', 5200000.0000, 'active'),
         ($3, $2, 'Rekening BRI Bisnis', 'bank', 'IDR', 21000000.0000, 'active')
       ON CONFLICT DO NOTHING`,
      [deterministicUUID("btk:a1"), tid, deterministicUUID("btk:a2")],
    );

    await tx.query(
      `INSERT INTO financial_categories (id, tenant_id, name, category_type, status)
       VALUES
         ($1, $2, 'Penjualan Batik & Kerajinan', 'income', 'active'),
         ($3, $2, 'Pembelian Kain & Pengrajin', 'expense', 'active')
       ON CONFLICT DO NOTHING`,
      [deterministicUUID("btk:cat_inc"), tid, deterministicUUID("btk:cat_exp")],
    );

    for (let i = 0; i < 10; i++) {
      const daysAgo = 9 - i;
      const occurredAt = daysAgoUTC(daysAgo, 5);
      const qty = 2 + (i % 3);
      const total = qty * 340000;
      const saleId = deterministicUUID(`btk:sale:${i}`);

      const insSale = await tx.query(
        `INSERT INTO sales (id, tenant_id, customer_id, status, occurred_at, source_type, idempotency_key, total_amount, currency_code, created_by)
         VALUES ($1, $2, $3, 'completed', $4, 'demo', $5, $6::numeric, 'IDR', $7)
         ON CONFLICT DO NOTHING`,
        [saleId, tid, deterministicUUID(i % 2 === 0 ? "btk:c1" : "btk:c2"), occurredAt, `demo-btk-sale-${i}`, `${total}.0000`, actor],
      );
      if ((insSale.rowCount || 0) > 0) {
        await tx.query(
          `INSERT INTO sale_items (id, tenant_id, sale_id, product_id, quantity, unit_price, discount, line_total)
           VALUES ($1, $2, $3, $4, $5::numeric, 340000.0000, 0, $6::numeric)
           ON CONFLICT DO NOTHING`,
          [deterministicUUID(`btk:saleitem:${i}`), tid, saleId, deterministicUUID("btk:p1"), `${qty}.0000`, `${total}.0000`],
        );
      }

      await tx.query(
        `INSERT INTO financial_transactions (
           id, tenant_id, account_id, category_id, direction, amount, currency_code,
           occurred_at, source_type, reference_id, description, idempotency_key, created_by
         ) VALUES ($1, $2, $3, $4, 'income', $5::numeric, 'IDR', $6, 'demo', $7, $8, $9, $10)
         ON CONFLICT DO NOTHING`,
        [
          deterministicUUID(`btk:tx-inc:${i}`),
          tid,
          deterministicUUID(i % 2 === 0 ? "btk:a1" : "btk:a2"),
          deterministicUUID("btk:cat_inc"),
          `${total}.0000`,
          occurredAt,
          `DEMO-BTK-${String(i + 1).padStart(2, "0")}`,
          `Penjualan galeri batik ke-${i + 1} (Demo)`,
          `demo-btk-tx-inc-${i}`,
          actor,
        ],
      );

      if (i % 4 === 0) {
        await tx.query(
          `INSERT INTO financial_transactions (
             id, tenant_id, account_id, category_id, direction, amount, currency_code,
             occurred_at, source_type, reference_id, description, idempotency_key, created_by
           ) VALUES ($1, $2, $3, $4, 'expense', 750000.0000, 'IDR', $5, 'demo', $6, $7, $8, $9)
           ON CONFLICT DO NOTHING`,
          [
            deterministicUUID(`btk:tx-exp:${i}`),
            tid,
            deterministicUUID("btk:a2"),
            deterministicUUID("btk:cat_exp"),
            daysAgoUTC(daysAgo, 8),
            `DEMO-BTK-EXP-${i}`,
            "Setoran pengrajin batik tulis Imogiri (Demo)",
            `demo-btk-tx-exp-${i}`,
            actor,
          ],
        );
      }
    }

    await tx.query(
      `INSERT INTO stock_movements (id, tenant_id, product_id, movement_type, quantity_delta, occurred_at, source_type, reference_id, created_by)
       VALUES
         ($1, $2, $3, 'in', 45.0000, $4, 'purchase', 'DEMO-BTK-PO-01', $5),
         ($6, $2, $3, 'out', -18.0000, $7, 'sale', 'DEMO-BTK-SALES-01', $5)
       ON CONFLICT (id) DO NOTHING`,
      [deterministicUUID("btk:m1"), tid, deterministicUUID("btk:p1"), daysAgoUTC(9, 4), actor, deterministicUUID("btk:m2"), daysAgoUTC(2, 6)],
    );
  });
}

async function main() {
  assertSafeEnvironment();

  const databaseURL = resolveDatabaseURL();
  if (!databaseURL) {
    console.error(
      "[ERROR] DATABASE_URL not found. Set DATABASE_URL or configure frontend/.env.local / backend/.env / .env.",
    );
    process.exit(1);
  }

  const { Pool, hashPassword } = await loadDependencies();
  const pool = new Pool({ connectionString: databaseURL, max: 4, connectionTimeoutMillis: 8000 });

  try {
    await verifySchemaReady(pool);

    const summary = await seedIdentity(pool, hashPassword);
    await seedCoffeeTenant(pool);
    await seedServiceTenant(pool);
    await seedBatikTenant(pool);

    console.log("CUANIH demo seed completed safely (non-destructive, idempotent).");
    console.log(
      `  Tenants newly created: ${summary.tenantsInserted} | Demo users newly created: ${summary.usersInserted} | Memberships newly created: ${summary.membershipsInserted}`,
    );
    console.log("  Demo password (all demo accounts): " + DEMO_PASSWORD);
    console.log("  Accounts:");
    for (const u of USERS) {
      const roles =
        u.memberships.length === 0
          ? "0 businesses (onboarding / invite target)"
          : u.memberships
              .map((m) => {
                const tName = Object.values(TENANTS).find((t) => t.id === m.tenantId)?.name ?? m.tenantId;
                return `${m.role} @ ${tName}`;
              })
              .join(", ");
      console.log(`    - ${u.email} (${u.name}): ${roles}`);
    }
  } finally {
    await pool.end();
  }
}

main().catch((err) => {
  console.error("[ERROR] Demo seed failed:", err?.message || err);
  process.exit(1);
});
