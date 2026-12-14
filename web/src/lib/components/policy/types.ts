import type { PolicyDoc } from '#lib/policy.ts';

/** What every policy section gets from the page. */
export interface SectionProps {
	doc: PolicyDoc;
	canEdit: boolean;
	/** Applies a change to a copy of the policy and writes it to the draft. */
	edit: (change: (d: PolicyDoc) => void) => void;
	sug: Suggestions;
}

export interface Suggestions {
	/** Rule sources: *, users, groups, tags, hosts, autogroups. */
	src: string[];
	/** Rule destinations (adds autogroup:self / internet). */
	dst: string[];
	/** Tag owners and auto approvers: users, groups, tags. */
	owners: string[];
	/** Group members: users. */
	users: string[];
	/** Tags seen on nodes but not declared in tagOwners. */
	tags: string[];
	/** Node count per tag. */
	tagNodes: Record<string, number>;
}
