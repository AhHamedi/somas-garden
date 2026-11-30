# FRED mixed-plot blight study

This study measures whether non-FRED residents fare differently when they
share a plot with FRED agents. It runs matched mixed and control plots in the
same world, randomizes which side of each pair receives FRED by seed, and
includes a FRED-only versus Locust-only reference pair. Built-in teams remain
in the mixed world, so this examines FRED in mixed societies rather than a
FRED-only simulation.

Run it from the repository root:

```sh
python3 experiments/fred/blight_plot_study.py \
  --seeds 12 --days 30 --months 4 \
  --starting-stock 0.8 --weather-persistence 0.6 \
  --blight 0.12 --growth-percent 40 --daily-food 2
```

The environment flags are independently configurable. The script stages the
Group 5 source into a temporary build directory, compiles the study adapter,
runs the simulation without the UI, then writes a CSV, Markdown summary and
SVG chart under `.local/agent-experiments/fred-blight/`. That output location
is Git-ignored; no simulation results need to be committed.

For a quick smoke run, use `--seeds 2 --days 5 --months 1`. Increase the seed
count before drawing conclusions from small differences. The mixed-plot
comparison is exploratory: gifts and relief still cross plot boundaries, so
the matched controls can influence one another.
