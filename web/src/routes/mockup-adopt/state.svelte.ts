import type { Group, Row, Server } from './data';

export class Picks {
	unpicked = $state<string[]>([]);
	open = $state<string[]>([]);
	constructor(
		public servers: Server[],
		unpicked: string[],
		open: string[]
	) {
		this.unpicked = unpicked;
		this.open = open;
	}
	get rows(): Row[] {
		return this.servers.flatMap((s) => s.groups.flatMap((g) => g.rows));
	}
	get picked(): Row[] {
		return this.rows.filter((r) => this.on(r));
	}
	get many() {
		return this.servers.length > 1;
	}
	on = (r: Row) => !this.unpicked.includes(r.id);
	set = (r: Row, on: boolean) =>
		(this.unpicked = on ? this.unpicked.filter((k) => k !== r.id) : [...this.unpicked, r.id]);
	count = (g: Group) => g.rows.filter(this.on).length;
	setGroup = (g: Group, on: boolean) => {
		const ids = g.rows.map((r) => r.id);
		const rest = this.unpicked.filter((k) => !ids.includes(k));
		this.unpicked = on ? rest : [...rest, ...ids];
	};
	isOpen = (g: Group) => this.open.includes(g.id);
	toggle = (g: Group) =>
		(this.open = this.isOpen(g) ? this.open.filter((k) => k !== g.id) : [...this.open, g.id]);
}
