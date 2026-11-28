import { COMPLEXITY_TIER_VALUES, DecisionTier, ModelRouterTarget } from "@/lib/types/complexityRouter";
import { DEFAULT_ROUTING_TARGET, RoutingFallbackFormData, RoutingTargetFormData } from "@/lib/types/routingRules";

// A target in the form: one model for one tier, with the fallbacks that go
// with it.
export interface TierTargetFormData extends RoutingTargetFormData {
	tier: DecisionTier;
	fallbacks: RoutingFallbackFormData[];
}

// An edit to the targets, applied to the latest list. One user action can
// make several edits in a row, as picking a provider sets it and clears the
// model and key, so each edit must build on the one before it rather than on
// the list the form last rendered.
export type TierTargetsUpdate = (targets: TierTargetFormData[]) => TierTargetFormData[];

// Changes the fields of the target at index, its place in the whole list.
export const updateTargetAt =
	(index: number, changes: Partial<TierTargetFormData>): TierTargetsUpdate =>
	(targets) =>
		targets.map((target, i) => (i === index ? { ...target, ...changes } : target));

// Adds a target to a tier, weighted with whatever the tier's other targets
// leave of 1.
export const addTargetTo =
	(tier: DecisionTier): TierTargetsUpdate =>
	(targets) => {
		const used = targets.filter((target) => target.tier === tier).reduce((sum, target) => sum + (target.weight || 0), 0);
		return [...targets, { ...DEFAULT_ROUTING_TARGET, tier, weight: Math.max(0, parseFloat((1 - used).toFixed(4))), fallbacks: [] }];
	};

// Removes the target at index.
export const removeTargetAt =
	(index: number): TierTargetsUpdate =>
	(targets) =>
		targets.filter((_, i) => i !== index);

// heaviestTarget returns the target with the highest weight, the first of
// equal ones, or undefined when there is none. It is the target the routers
// list shows for a router or a tier.
export function heaviestTarget<T extends { weight: number }>(targets: readonly T[]): T | undefined {
	let heaviest: T | undefined;
	for (const target of targets) {
		if (!heaviest || target.weight > heaviest.weight) heaviest = target;
	}
	return heaviest;
}

// targetsByTier groups a classifier router's targets by tier, in tier order,
// each tier heaviest first. A target without a tier is left out.
export function targetsByTier(targets: readonly ModelRouterTarget[]): Record<DecisionTier, ModelRouterTarget[]> {
	const byTier = Object.fromEntries(COMPLEXITY_TIER_VALUES.map((tier) => [tier, [] as ModelRouterTarget[]])) as Record<
		DecisionTier,
		ModelRouterTarget[]
	>;
	for (const target of targets) {
		if (target.tier && target.tier in byTier) byTier[target.tier].push(target);
	}
	for (const tier of COMPLEXITY_TIER_VALUES) byTier[tier].sort((a, b) => b.weight - a.weight);
	return byTier;
}

// targetShare is a target's share of the weight of the targets it is chosen
// among, as a whole percentage; undefined when they carry no weight.
export function targetShare(target: { weight: number }, among: readonly { weight: number }[]): number | undefined {
	const total = among.reduce((sum, candidate) => sum + (candidate.weight > 0 ? candidate.weight : 0), 0);
	if (total <= 0) return undefined;
	return Math.round((Math.max(target.weight, 0) / total) * 100);
}

// distinctModelCount counts the different models targets send to, a provider
// and model pair each; a target that names neither keeps the request's model
// and counts as one more.
export function distinctModelCount(targets: readonly ModelRouterTarget[]): number {
	return new Set(targets.map((target) => `${target.provider ?? ""}/${target.model ?? ""}`)).size;
}