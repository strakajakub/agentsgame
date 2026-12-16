import { api } from './api';
import { ui, type FactionInfo, type ActName } from './i18n.svelte';

export interface RoleRow {
	role: string;
	cover?: string;
}

export interface Me {
	id: number;
	realName: string;
	agentName: string;
	agentCode: string;
	lang: 'cs' | 'en';
	factionId: number;
	realFactionId?: number;
	isChief: boolean;
	isDouble: boolean;
	roles: RoleRow[] | null;
	wallet: number;
	paralyzedUntil: number;
	// traitors mode
	side?: 'traitor' | 'faithful';
	alive?: boolean;
	fellows?: { id: number; realName: string; agentName: string; alive: boolean }[];
}

export interface EventInfo {
	id: number;
	name: string;
	phase: 'setup' | 'selection' | 'game' | 'ended';
	lang: 'cs' | 'en';
	minFactionSize: number;
	selectionDeadline: number;
	act: number;
	actStartedAt: number;
	acts: ActName[];
	mode: 'factions' | 'traitors';
}

export const session = $state<{
	me: Me | null;
	event: EventInfo | null;
	factions: FactionInfo[];
	loaded: boolean;
	error: string | null;
}>({ me: null, event: null, factions: [], loaded: false, error: null });

// Server time in seconds, ticking every second; corrected for clock skew between phone and server.
export const clockState = $state({ now: Math.floor(Date.now() / 1000), skew: 0 });

export function startClock(): () => void {
	const id = setInterval(() => {
		clockState.now = Math.floor(Date.now() / 1000) + clockState.skew;
	}, 1000);
	return () => clearInterval(id);
}

export function syncClock(serverNow: number) {
	clockState.skew = serverNow - Math.floor(Date.now() / 1000);
	clockState.now = serverNow;
}

export async function refreshMe() {
	try {
		const data = await api<{ me: Me; event: EventInfo; factions: FactionInfo[]; now: number }>('/me');
		session.me = data.me;
		session.event = data.event;
		session.factions = data.factions;
		session.error = null;
		ui.lang = data.me.lang;
		syncClock(data.now);
	} catch (e: any) {
		session.me = null;
		session.error = e?.code ?? 'error';
	} finally {
		session.loaded = true;
	}
}

export function factionById(id: number | undefined): FactionInfo | undefined {
	return session.factions.find((f) => f.id === id);
}
