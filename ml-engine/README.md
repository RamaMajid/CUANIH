# Python ML Engine Starter

Create and activate a virtual environment, then:

```bash
pip install -r requirements.txt
uvicorn app.main:app --reload --port 8001
```

Health endpoint: `http://localhost:8001/health`.

No training or inference model is included yet. Implement a use case only after data definitions, quality gates, baseline and evaluation protocol are agreed.
