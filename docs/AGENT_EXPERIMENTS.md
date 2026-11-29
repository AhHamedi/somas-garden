# Agent experiment runner

The experiment runner is shared by all coursework groups. It takes a team's
existing Go `Decide(View) Action` function, runs it through the native
`society.World` engine without the UI, and compares it with selected built-in
policies.

## Test a group agent source

Point the runner at the group's `agent.go`. It stages a temporary copy with the
shared adapter, so the group submission and its folder stay untouched. For
multi-file agents, repeat `--agent-file` for each source file:

```sh
python3 experiments/agenttest/run.py \
  --agent-file teams/group-4/agent.go \
  -- -agent-name Dialists -seed 42 -seeds 1 \
  -agent-copies 10 -opponent-copies 10 \
  -opponents sunchaser,envoy,baron,locust,tinkerer
```

For teams that want the runner in their own Go package, copy
[`strategy_main.go.tmpl`](../experiments/agenttest/strategy_main.go.tmpl) beside
their source as `experiment_main.go`, then use `--strategy-dir <path>` instead.

## Run an explicit sweep

From the repository root:

```sh
python3 experiments/agenttest/run.py \
  --agent-file teams/group-4/agent.go \
  -- -agent-name Dialists -seed 42 -seeds 8 \
  -agent-copies 10 -opponent-copies 10 \
  -opponents sunchaser,envoy,baron,locust,tinkerer \
  -days 30 -months 3 -plots 6 \
  -sweep startingStock=0.6,0.8 \
  -sweep blightChance=0.04,0.12
```

Each comma-separated sweep is crossed with the other sweeps and run over the
same sequence of seeds. The runner writes one result row per team, scenario and
seed. Each row includes the applied game settings, mean score, survivor count
and fraction, exclusions, stored food and field food. By default it writes to
`.local/agent-experiments/<agent-name>/results.csv`, which Git ignores. Set
`-output path.csv` to choose a different location, or `-output -` to stream CSV
to stdout.

`-set` changes a game setting for the whole run. `-sweep` varies a setting:

```sh
-set dailyFood=3
-sweep dailyGrowthPercent=20,40,60
-sweep weatherRates='[12,8,4];[8,4,2]'
```

The setting names are the JSON names in `society.Settings` (for example
`dailyFood`, `weatherPersistence`, `blightChance`, and `dailyGrowthPercent`).
Scalar alternatives are comma-separated. Array or object alternatives are
JSON values separated by semicolons. Numeric inclusive ranges use
`start:stop[:step]`, for example `-sweep dailyFood=1:4:1` or
`-sweep startingStock=0.4:1.0:0.2`.

## Reuse a JSON configuration

[`example.json`](../experiments/agenttest/example.json) shows the config format.
It can define the tested agent name and population, opponent policies and
population, seed range, base settings, and any number of setting sweeps:

```sh
python3 experiments/agenttest/run.py \
  --agent-file teams/group-4/agent.go \
  -- -config experiments/agenttest/example.json
```

Command-line options override values from the config. `-opponents` accepts the
built-in policy names `warden`, `tinkerer`, `locust`, `envoy`, `baron`,
`sunchaser`, `minimalist`, `stockpiler` and `feaster`; display names such as
`Sunchasers` also work. The experiment runner uses one team for each selected
policy, with sizes set by `-opponent-copies`.

The config has an `agentParameters` field reserved for future strategy-specific
parameter sweeps. It must remain empty for now; current runs vary game settings
only. Teams can add a strategy adapter later without changing the shared
simulation and result format.

Use `-agent-copies` and `-opponent-copies` to control roster sizes. The engine's
`copies` setting is set to the opponent team size so agents that use that
setting as a population estimate have a consistent reference. Avoid sweeping
the `copies` setting; use the explicit team-size options instead.

## Local results

Generated CSVs, SVG charts, Python caches and result summaries under
`experiments/` are Git-ignored. The runners and example configs remain
trackable. To keep a result, copy it somewhere outside the ignored result
locations or update the ignore rule intentionally.
