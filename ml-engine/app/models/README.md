# Models

Organize model code by use case (demand, cash flow, anomaly candidates, etc.).

Every candidate model must:
- have a simple baseline comparator;
- use time-aware validation for forecasting;
- record dataset/features/version/configuration;
- report uncertainty and data sufficiency where appropriate;
- avoid claiming business outcomes from weak evaluation.
