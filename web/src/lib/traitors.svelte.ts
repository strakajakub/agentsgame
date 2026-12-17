// Shared state of the traitors mode: public game state and the polls open for this player.
import { api } from './api';
import { syncClock } from './session.svelte';

export interface TrPerson {
	id: number;
	realName: string;
	verified?: boolean;
}
export interface TrDead extends TrPerson {
	agentName: string;
	kind: 'executed' | 'murdered';
	side?: 'traitor' | 'faithful';
}
export interface TrAgent {
	ak: string;
	agentName: string;
	alive: boolean;
}
export interface TrState {
	round: number;
	rounds: number;
	phase: '' | 'task' | 'reward' | 'oracle' | 'trial' | 'night' | 'ended';
	phaseStartedAt: number;
	phaseSeconds: number;
	alive: TrPerson[];
	dead: TrDead[];
	agents: TrAgent[];
	leaks: string[];
	winner?: 'traitor' | 'faithful';
	traitors?: { realName: string; agentName: string }[];
	task?: any;
	shieldUsed?: boolean;
	abilities?: string[];
	known?: { id: number; realName: string; agentName: string; how: 'self' | 'fellow' | 'shown' | 'seduced' | 'reveal' | 'dead'; round?: number; alive: boolean }[];
	identity?: { poseGone?: boolean; showsLeft?: number; showsPerRound?: number; pose?: string; codeActive?: boolean; seen: { realName: string; agentName: string; alive: boolean }[]; seenBy: number; needed: number; percent: number; verified: boolean };
	polls?: { kind: string; votes: number; voters: number; runoff: boolean }[];
	now: number;
}
export interface TrPollInfo {
	id: number;
	kind: string;
	round: number;
	targetType: 'agent' | 'player';
	runoff: boolean;
	candidates: { key: string; label: string; votes?: number }[];
	myVote: string;
	votes: number;
	voters: number;
	canVote: boolean;
}

export const tr = $state<{ state: TrState | null; polls: TrPollInfo[] }>({ state: null, polls: [] });

export async function loadTr() {
	try {
		const d = await api<TrState>('/t/state');
		syncClock(d.now);
		tr.state = d;
	} catch {
		/* not a traitors game or not started */
	}
}

export async function loadPolls() {
	try {
		tr.polls = (await api<{ polls: TrPollInfo[] }>('/t/polls')).polls;
	} catch {
		tr.polls = [];
	}
}

export function pollTitle(p: { kind: string; runoff?: boolean }): string {
	return p.kind === 'trial' && p.runoff ? 'tr.poll.trialRunoff' : 'tr.poll.' + p.kind;
}
