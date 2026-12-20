# Business modules

Suggested module layout after architecture validation:

```text
modules/
  identity/
  tenancy/
  authorization/
  audit/
  catalog/
  sales/
  purchasing/
  inventory/
  finance/
  imports/
  analytics/
  recommendations/
  ai_tools/
```

Each module should own its application use cases, domain types and persistence interfaces. Avoid circular imports and cross-module table writes.
