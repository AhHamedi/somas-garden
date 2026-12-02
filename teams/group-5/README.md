# Team F.R.E.D. strategy

FRED is a cooperative strategy for sharing a renewable but uncertain resource. It tries to keep a plot productive through restrained harvesting, adaptive local rules and coordination between plots. It also has a survival fallback: when a field is already collapsing, an individual protects its own food supply instead of relying on restraint that other residents are not showing.

This guide explains what the Group 5 agent does and how its design connects to the SOMAS module material. The lecture links are conceptual: FRED is a programmed coursework strategy, not a complete implementation of any one theory or institution.

## The strategy in one pass

1. **Choose a plot with a workable social and resource position.** Avoid groups with several residents whose learned trust is very low; among the remaining plots, prefer less crowding and a more trusted population.
2. **Share harvest access by need and trust.** Rank residents with higher trust first. Break ties by current food balance, then agent ID. Ask for a conservative amount based on a forecast of the field and next day's growth.
3. **Create local institutions when useful.** FRED agents sometimes sponsor founding and policy motions. A proposal is not repeated while the same motion is already pending. Enough residents must vote for founding and cover the mind cost.
4. **Use elected roles to coordinate.** A Trade representative pools donations and sends gifts, prioritising plots that need aid after blight. A Justice representative reviews recorded breaches and can apply graduated sanctions.
5. **Update private experience at day close.** Public actions change trust estimates, field forecasts, remembered office holders, breach records and responses to failed ballots. Trust gradually fades at month end.
6. **Protect survival under severe shortage.** When evidence suggests a plot is collapsing through over-harvest, FRED stores enough food for its own remaining days. This fallback is conditional, not the cooperative target.

## What FRED does by phase

| Game phase | FRED's policy | Main code |
| --- | --- | --- |
| Placement | Minimise the number of residents below the low-trust threshold, then favour lower crowding and higher average trust. | [`placement.go`](placement.go) |
| Harvest order | If the plot uses ranked harvest, order residents by trust, then available food, then ID. | [`harvest.go`](harvest.go) |
| Harvest | Use an adaptive request based on field stock, growth, plot capacity, the active quota and stored food. Observe an emergency fallback on a doomed field. | [`harvest.go`](harvest.go) |
| Founding and proposals | When there is time, sponsor government, Trade and Justice appointments, a local quota, ranked harvest, and restoration of the default vote threshold if another rule raised it. | [`governance.go`](governance.go) |
| Voting | Vote on preferred candidates and policies. Prioritise founding, dissolution, Trade, quota and other institutional ballots; spend scarce mind and tokens in that order. Add voters after a backed ballot fails, then scale participation back after success. | [`voting.go`](voting.go), [`governance.go`](governance.go) |
| Transfers | Residents donate surplus to their local Trade holder. Trade sends relief to blighted plots, or may make a small local gift to a hungry resident. If a FRED resident would still die after eating all their food, it first offers the carrots to its local Trade holder, then divides expected overflow among up to three of the most trusted local residents with nonnegative trust. Justice submits evidence-backed orders. | [`trade.go`](trade.go), [`justice.go`](justice.go) |
| Eating | Reserve an ordinary meal, manage personal stores and avoid eating pooled donations. Free mind is used for thinking. | [`trade.go`](trade.go), [`governance.go`](governance.go) |
| Day close and month end | Read public action receipts, assess compliance and outcomes, update trust and field memory, and apply monthly trust forgiveness. | [`day_close.go`](day_close.go), [`evidence.go`](evidence.go), [`trust.go`](trust.go), [`memory.go`](memory.go) |

All FRED residents run the same policy, but each resident has its own JSON memory. A deterministic random draw decides which residents act as the day's proposal clerks or extra voters. This spreads mind costs across a large team instead of having every copy submit every motion.

## How the strategy relates to the modules

### Shared-resource cooperation and game theory

The carrots are a **common-pool resource**: residents can access the same field, and one resident's harvest leaves less for everyone else. This creates the collective-action tension covered in **P2-L3 Game Theory** and **P2-L6 Ostrom Institution Theory**. Individually taking extra food can be attractive in the short term while making the group worse off through depletion.

FRED's normal harvest policy responds with a forecast rather than a fixed “always take the maximum” rule. `nextQuota` estimates post-harvest stock and expected regrowth, and `harvest` respects the active quota except when an immediate meal shortfall justifies a limited breach. When the field is already below the need line and yesterday's harvest indicates continued overuse, `doomedField` switches to self-protection. That fallback makes the tension explicit: cooperation is valuable while it can preserve the commons, but an individual cannot assume that others will cooperate once collapse is underway.

### Institutions, rules and self-organisation

**P1-L1 Autonomous Agents & Multi-Agent Systems** introduces institutionalised power: an action by an authorised role can change an institutionally recognised state. In FRED, residents propose and vote; elected Trade and Justice holders have powers that ordinary residents do not have. **P1-L2 Autonomic & Self-Organising Systems** and **P2-L6** connect to the strategy's attempt to adjust plot rules in response to changing resource conditions.

FRED can propose a limited harvest quota based on its stock forecast, elect or replace role holders, restore ranked harvesting, and undo an unusually high rule-change threshold. This is a small self-organisation loop: observe conditions, propose a rule or role change through the available procedure, then update memory from the outcome. It does not autonomously rewrite rules outside the game's ballot process.

### Collective choice and voting

The proposals and ballots connect to **P2-L4 Computational Social Choice** and the collective-choice arrangements discussed in **P2-L6**. FRED uses ranked orders for harvest and token-weighted votes for institutions. Its randomised clerk and escalation mechanisms are practical coordination choices for a team whose members do not have a shared-team label in their observations.

The policy is intentionally selective about mind expenditure. Every accepted Yes or No vote costs mind, so FRED abstains when a motion does not need its support or opposition. When a FRED-backed motion fails, more team members join key ballots on the next attempt. This is a heuristic for overcoming coordination failure, not a claim that majority or token voting always finds the best decision. The knowledge-management lectures also warn that aggregating individual judgements can create inconsistent outcomes; FRED does not solve that broader problem.

### Monitoring, trust and social relations

The agent uses public action receipts as evidence. **P3-L08 Social Relations** and **P3-L09 Knowledge Management** provide useful lenses for this memory: the code stores dyadic trust estimates and uses them when choosing plots, harvest order, nominees and gifts. Trust rises for observed contributions such as pledges, quota compliance and successful relief; it falls for breaches, skipped relief, misuse of donations and some vote disagreements. Scores are bounded, and month-end forgiveness multiplies them by 0.8.

This is a compact reputation heuristic, not a model of human belief, friendship or social networks. In particular, agreement with FRED's own vote slightly affects trust, so the score can reward alignment as well as helpful behaviour. The trust values should be interpreted as policy signals used by the agent, not as objective measures of character.

### Dispute resolution and computational justice

**P2-L5 Alternative Dispute Resolution** and **P3-L7 Computational Justice** distinguish responding to a breach from distributing resources fairly. FRED's Justice role uses recorded evidence and a graduated response: a first offence or a breach while the resident's store was empty receives a warning; repeated offences can move to last place in the harvest queue and then a fine. Justice is also assessed for missed sanctions, while fining an empty-store resident reduces trust in the office holder.

That distinction matters. FRED does not sanction every excess harvest automatically: the code preserves an emergency exception for a resident who lacks enough food for an ordinary meal. The agent is trying to balance compliance with need and proportionality, but its evidence and thresholds are simplified. Sanctions depend on a government and an elected Justice holder being in place.

### Ostrom's design principles and governance

The clearest connections to **P2-L6 Ostrom Institution Theory**, **P3-L7 Computational Justice** and **P3-L10 Governance** are:

- **Collective choice:** residents can propose and vote on local rules and office holders.
- **Monitoring:** the agent reads a public record of harvests, donations, gifts and sanctions.
- **Graduated sanctions:** Justice can escalate responses to repeated breaches.
- **Conflict resolution and cooperation across plots:** elected Trade representatives route relief to a plot with blight.
- **Adaptation:** quotas respond to stock and expected regrowth; failed ballots change how many FRED residents participate next time.

These are partial correspondences, not a claim that FRED meets all of Ostrom's principles. It does not establish fully negotiated boundaries, locally crafted rules with all affected residents, independent monitoring, low-cost conflict-resolution forums, or recognition by external authorities. Trade and Justice are code-level roles within the simulator, not real-world institutions.

## Design choices and trade-offs

- **Need and sustainability:** ordinary harvesting follows a field forecast and a changing quota; it is not a guarantee that the plot will remain viable if other residents take more.
- **Need versus equal treatment:** harvest priority uses trust and current food balance rather than a pure equal-share allocation. This may help residents who are short of food, but it is not a neutral fairness rule.
- **Cooperation versus self-preservation:** the doomed-field fallback stores food for the individual and stops ordinary residents from donating that day. An elected Trade holder can still route stored surplus. This can protect FRED residents while weakening collective recovery.
- **Trust versus dissent:** vote disagreement can lower trust slightly. That may help coordinate a consistent team policy, but it risks treating legitimate dissent as a negative signal.
- **Efficiency versus participation cost:** probabilistic clerks limit proposal costs; ballot failure brings more voters in. Some ballots may still fail or take several days.
- **Relief versus local reserves:** Trade sends only surplus after reserving a meal and a small personal store. The amount of aid therefore depends on local abundance and representative capacity.

## Code map

- [`agent.go`](agent.go) dispatches the simulator callbacks.
- [`memory.go`](memory.go) defines the state saved separately for each FRED resident.
- [`harvest.go`](harvest.go) handles harvest ranking, quotas and the collapse check.
- [`governance.go`](governance.go) defines proposal selection, nominations, founding pledges and participation sampling.
- [`voting.go`](voting.go) chooses ballots, allocates tokens and adapts after failures.
- [`trade.go`](trade.go) handles meals, donations, gifts and cross-plot relief.
- [`justice.go`](justice.go) records breach evidence and chooses sanctions.
- [`evidence.go`](evidence.go), [`trust.go`](trust.go) and [`day_close.go`](day_close.go) interpret public events and update memory.
- [`team.json`](team.json) gives the team's display name.

For the simulator interface and action semantics, see the project [agent API guide](../../docs/AGENT_API.md). For the existing mixed-plot blight experiment, see [FRED's blight study](../../docs/FRED_BLIGHT_PLOT_STUDY.md). That study examines outcomes; the strategy explanation here does not claim that FRED outperforms other teams without evidence from a specified experiment.
