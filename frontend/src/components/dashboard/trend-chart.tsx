"use client";

export interface ChartDataPoint {
  label: string;
  value: number;
  kind: "actual" | "estimate" | "forecast";
  lower?: number;
  upper?: number;
}

interface TrendChartProps {
  title: string;
  unitLabel: string;
  points: ChartDataPoint[];
}

export function TrendChart({ title, unitLabel, points }: TrendChartProps) {
  if (points.length === 0) {
    return (
      <div className="empty-state">
        No data points available to plot for {title}. Record operational entries or run a forecast first.
      </div>
    );
  }

  const width = 680;
  const height = 220;
  const padLeft = 64;
  const padRight = 20;
  const padTop = 20;
  const padBottom = 34;
  const plotW = width - padLeft - padRight;
  const plotH = height - padTop - padBottom;

  const allVals: number[] = [];
  for (const p of points) {
    allVals.push(p.value);
    if (typeof p.lower === "number") allVals.push(p.lower);
    if (typeof p.upper === "number") allVals.push(p.upper);
  }
  const minVal = Math.min(...allVals, 0);
  const maxVal = Math.max(...allVals, 1);
  const span = maxVal - minVal || 1;

  const xFor = (i: number) =>
    points.length === 1 ? padLeft + plotW / 2 : padLeft + (i / (points.length - 1)) * plotW;
  const yFor = (v: number) => padTop + plotH - ((v - minVal) / span) * plotH;

  const actualCoords = points
    .map((p, idx) => ({ p, idx, x: xFor(idx), y: yFor(p.value) }))
    .filter((item) => item.p.kind === "actual");
  const estimateCoords = points
    .map((p, idx) => ({ p, idx, x: xFor(idx), y: yFor(p.value) }))
    .filter((item) => item.p.kind === "estimate");
  const forecastCoords = points
    .map((p, idx) => ({ p, idx, x: xFor(idx), y: yFor(p.value) }))
    .filter((item) => item.p.kind === "forecast");

  const toPolyline = (list: Array<{ x: number; y: number }>) =>
    list.map((pt) => `${pt.x.toFixed(1)},${pt.y.toFixed(1)}`).join(" ");

  // Uncertainty polygon for forecast points with lower/upper bounds
  const boundedForecast = forecastCoords.filter(
    (item) => typeof item.p.lower === "number" && typeof item.p.upper === "number",
  );
  const bandPoints =
    boundedForecast.length >= 2
      ? [
          ...boundedForecast.map((item) => `${item.x.toFixed(1)},${yFor(item.p.upper as number).toFixed(1)}`),
          ...boundedForecast
            .slice()
            .reverse()
            .map((item) => `${item.x.toFixed(1)},${yFor(item.p.lower as number).toFixed(1)}`),
        ].join(" ")
      : "";

  const tickValues = [minVal, minVal + span / 2, maxVal];
  const firstLabel = points[0]?.label ?? "";
  const midLabel = points[Math.floor(points.length / 2)]?.label ?? "";
  const lastLabel = points[points.length - 1]?.label ?? "";

  return (
    <div className="chart-box">
      <div className="card-header">
        <h3>{title}</h3>
        <div className="action-row">
          <span className="status-pill status-active">ACTUAL (Solid / Circle)</span>
          {estimateCoords.length > 0 ? (
            <span className="status-pill status-warning">ESTIMATE (Dashed / Square)</span>
          ) : null}
          {forecastCoords.length > 0 ? (
            <span className="status-pill status-info">FORECAST (Dotted / Diamond + Band)</span>
          ) : null}
        </div>
      </div>

      <svg
        viewBox={`0 0 ${width} ${height}`}
        className="trend-svg"
        role="img"
        aria-label={`${title} trend chart in ${unitLabel} with ${points.length} plotted points`}
      >
        <title>{title}</title>

        {/* Horizontal gridlines and Y-axis ticks */}
        {tickValues.map((val, idx) => {
          const y = yFor(val);
          return (
            <g key={idx}>
              <line
                x1={padLeft}
                y1={y}
                x2={width - padRight}
                y2={y}
                stroke="var(--border)"
                strokeWidth="1"
              />
              <text
                x={padLeft - 8}
                y={y + 4}
                textAnchor="end"
                fill="var(--text-secondary)"
                fontSize="11"
                fontFamily="var(--font-data)"
              >
                {val.toLocaleString("en-US", { maximumFractionDigits: 1 })}
              </text>
            </g>
          );
        })}

        {/* Forecast uncertainty band */}
        {bandPoints ? <polygon points={bandPoints} fill="var(--info)" fillOpacity="0.16" /> : null}

        {/* Actual solid line */}
        {actualCoords.length >= 2 ? (
          <polyline
            fill="none"
            stroke="var(--brand-primary)"
            strokeWidth="2.5"
            points={toPolyline(actualCoords)}
          />
        ) : null}

        {/* Estimate dashed line */}
        {estimateCoords.length >= 2 ? (
          <polyline
            fill="none"
            stroke="var(--brand-secondary)"
            strokeWidth="2.2"
            strokeDasharray="6 4"
            points={toPolyline(estimateCoords)}
          />
        ) : null}

        {/* Forecast dotted line */}
        {forecastCoords.length >= 2 ? (
          <polyline
            fill="none"
            stroke="var(--info)"
            strokeWidth="2.5"
            strokeDasharray="3 3"
            points={toPolyline(forecastCoords)}
          />
        ) : null}

        {/* Distinct marker shapes per provenance kind (never color alone) */}
        {actualCoords.map((pt) => (
          <circle key={`a-${pt.idx}`} cx={pt.x} cy={pt.y} r="4" fill="var(--brand-primary)" />
        ))}
        {estimateCoords.map((pt) => (
          <rect
            key={`e-${pt.idx}`}
            x={pt.x - 3.5}
            y={pt.y - 3.5}
            width="7"
            height="7"
            fill="var(--brand-secondary)"
          />
        ))}
        {forecastCoords.map((pt) => (
          <polygon
            key={`f-${pt.idx}`}
            points={`${pt.x},${pt.y - 4.5} ${pt.x + 4.5},${pt.y} ${pt.x},${pt.y + 4.5} ${pt.x - 4.5},${pt.y}`}
            fill="var(--info)"
          />
        ))}

        {/* X-axis boundary labels */}
        <text x={padLeft} y={height - 10} fill="var(--text-secondary)" fontSize="11" fontFamily="var(--font-data)">
          {firstLabel}
        </text>
        {points.length > 2 ? (
          <text
            x={padLeft + plotW / 2}
            y={height - 10}
            textAnchor="middle"
            fill="var(--text-secondary)"
            fontSize="11"
            fontFamily="var(--font-data)"
          >
            {midLabel}
          </text>
        ) : null}
        {points.length > 1 ? (
          <text
            x={width - padRight}
            y={height - 10}
            textAnchor="end"
            fill="var(--text-secondary)"
            fontSize="11"
            fontFamily="var(--font-data)"
          >
            {lastLabel}
          </text>
        ) : null}
      </svg>

      <p className="kpi-meta">
        Unit: <span className="mono">{unitLabel}</span> | Plotted points:{" "}
        <span className="mono">{points.length}</span> (Actual: {actualCoords.length}, Estimate:{" "}
        {estimateCoords.length}, Forecast: {forecastCoords.length})
      </p>
    </div>
  );
}

