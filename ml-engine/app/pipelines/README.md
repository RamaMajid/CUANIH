# ML Engine Data Pipelines

Data quality, schema validation, and leakage prevention gates executed prior to forecasting and model evaluation:

- Verifies required columns, numeric/date parsing, duplicate ratios, and minimum observation counts.
- Enforces chronological ordering and train/holdout split separation to prevent time-series leakage.
- Preserves tenant boundaries and keeps `demo` datasets separated from real business data.
