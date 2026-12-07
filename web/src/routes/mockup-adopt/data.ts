// Sample data for the adopt-step mockups (not shipped).
export type Row = {
	id: string;
	title: string;
	kind: 'collection' | 'playlist';
	itemCount: number;
	posters: { id: string; title: string }[];
};
export type Group = { id: string; library: string; rows: Row[] };
export type Server = { name: string; owned: boolean; groups: Group[] };

const posters = (slug: string, n: number) =>
	Array.from({ length: Math.min(n, 4) }, (_, i) => ({ id: `${slug}-${i}`, title: slug }));
const row = (title: string, itemCount: number, kind: Row['kind'] = 'collection'): Row => {
	const id = title.toLowerCase().replace(/[^a-z0-9]+/g, '-');
	return { id, title, kind, itemCount, posters: posters(id, itemCount) };
};

export const servers: Server[] = [
	{
		name: 'choicetv',
		owned: true,
		groups: [
			{
				id: 'anime',
				library: 'Anime Movies',
				rows: [
					row('Dragon Ball Collection', 16),
					row('Inuyasha Movie Collection', 4),
					row('Studio Ghibli', 16)
				]
			},
			{
				id: 'movies',
				library: 'Movies',
				rows: [
					row('Alien', 9),
					row('America First', 8),
					row('Back to the Future', 3),
					row('Bad Boys', 3),
					row('Blade Runner', 2),
					row('Bourne Identity', 3),
					row('Christmas', 37),
					row('DC Universe', 17),
					row('Die Hard', 4),
					row('Disaster', 5),
					row('Disney', 41),
					row('Documentaries', 22),
					row('Harry Potter', 8),
					row('Indiana Jones', 5),
					row('James Bond', 25),
					row('Jurassic Park', 6),
					row('Marvel Cinematic Universe', 33),
					row('Mission: Impossible', 7),
					row('Pixar', 27),
					row('Star Wars', 11),
					row('Toy Story', 4),
					row('Date night', 12, 'playlist'),
					row('Rainy Sunday', 9, 'playlist')
				]
			}
		]
	},
	{
		name: 'JVision',
		owned: false,
		groups: [
			{
				id: 'jv-movies',
				library: 'Movies',
				rows: [row('Kids movie night', 21, 'playlist'), row('Watch later', 14, 'playlist')]
			}
		]
	}
];

export const plural = (n: number, one: string) => `${n} ${one}${n === 1 ? '' : 's'}`;
export function things(list: Row[]): string {
	const c = list.filter((a) => a.kind === 'collection').length;
	const p = list.length - c;
	return [c ? plural(c, 'collection') : '', p ? plural(p, 'playlist') : '']
		.filter(Boolean)
		.join(' and ');
}
export function thingsShort(list: Row[]): string {
	const c = list.filter((a) => a.kind === 'collection').length;
	const p = list.length - c;
	return [c ? plural(c, 'collection') : '', p ? plural(p, 'playlist') : '']
		.filter(Boolean)
		.join(', ');
}
