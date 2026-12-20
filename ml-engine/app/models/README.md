# ML Engine Models

Forecasting, anomaly screening, and constrained decision models organized by business capability:

- **Demand Forecasting & Stockout Risk:** 7-day product demand forecasts evaluated chronologically against simple baselines, returning confidence intervals, `insufficient_data` when history is short, and capability-gated stockout risk.
- **Cash-Flow Forecasting:** 14-day net cash-flow projections built from verified daily inflows and outflows with uncertainty bands.
- **Anomaly Candidates:** Statistical outlier screening for financial transactions, flagged strictly for human review.
- **Scenario & Restock Optimization:** Pricing/margin, cash-flow stress, and constrained restock comparisons with explicit infeasibility reporting.
