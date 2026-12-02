import { render } from '@testing-library/svelte';
import { describe, expect, it } from 'vitest';
import Markdown from './Markdown.svelte';

const html = (text: string) => {
	const { container } = render(Markdown, { text });
	return container.firstElementChild as HTMLElement;
};

describe('Markdown', () => {
	it('renders bold, italic and inline code', () => {
		const root = html('**Ponyo** (8): a *playful* film, try `spirited away`.');
		expect(root.querySelector('strong')).toHaveTextContent('Ponyo');
		expect(root.querySelector('em')).toHaveTextContent('playful');
		expect(root.querySelector('code')).toHaveTextContent('spirited away');
		expect(root.textContent).toBe('Ponyo (8): a playful film, try spirited away.');
	});

	it('renders a bulleted list', () => {
		const root = html('Picks:\n- **Ponyo**: funny\n- Totoro');
		const items = [...root.querySelectorAll('ul > li')].map((li) => li.textContent?.trim());
		expect(items).toEqual(['Ponyo: funny', 'Totoro']);
		expect(root.querySelector('p')).toHaveTextContent('Picks:');
		expect(root.querySelector('ul li strong')).toHaveTextContent('Ponyo');
	});

	it('renders a numbered list from its first number', () => {
		const root = html('3. Heat\n4. Ronin');
		const ol = root.querySelector('ol')!;
		expect(ol).toHaveAttribute('start', '3');
		expect([...ol.querySelectorAll('li')].map((li) => li.textContent?.trim())).toEqual([
			'Heat',
			'Ronin'
		]);
	});

	it('renders one level of nested list', () => {
		const root = html('1. Ghibli\n   - Ponyo\n   - Totoro\n2. Pixar');
		const top = root.querySelectorAll(':scope > ol > li');
		expect(top).toHaveLength(2);
		expect([...top[0].querySelectorAll('ul > li')].map((li) => li.textContent?.trim())).toEqual([
			'Ponyo',
			'Totoro'
		]);
		expect(top[1].querySelector('ul')).toBeNull();
	});

	it('renders a heading as a bold paragraph, not big type', () => {
		const root = html('## Cosy picks\nTwo films.');
		expect(root.querySelector('h1, h2, h3, h4, h5, h6')).toBeNull();
		const ps = root.querySelectorAll('p');
		expect(ps[0].querySelector('strong')).toHaveTextContent('Cosy picks');
		expect(ps[1]).toHaveTextContent('Two films.');
	});

	it('keeps paragraphs and single line breaks', () => {
		const root = html('One\ntwo\n\nThree');
		const ps = root.querySelectorAll('p');
		expect(ps).toHaveLength(2);
		expect(ps[0].querySelectorAll('br')).toHaveLength(1);
		expect(ps[1]).toHaveTextContent('Three');
	});

	it('leaves snake_case and spaced asterisks as text', () => {
		const root = html('use filter_by_genre and 2 * 3 * 4');
		expect(root.querySelector('em, strong')).toBeNull();
		expect(root).toHaveTextContent('use filter_by_genre and 2 * 3 * 4');
	});

	it('renders HTML, images and links in a reply as inert text', () => {
		const text = [
			'<script>window.pwned = true</script>',
			'<img src=x onerror="window.pwned = true">',
			'![poster](https://example.com/x.png)',
			'[x](javascript:alert(1))'
		].join('\n\n');
		const root = html(text);
		expect(root.querySelector('script, img, a, iframe')).toBeNull();
		expect(root).toHaveTextContent('<script>window.pwned = true</script>');
		expect(root).toHaveTextContent('<img src=x onerror="window.pwned = true">');
		expect(root).toHaveTextContent('[x](javascript:alert(1))');
		expect((window as unknown as { pwned?: boolean }).pwned).toBeUndefined();
	});

	it('shows an unclosed ** as text, then bold once it closes', async () => {
		const { container, rerender } = render(Markdown, { text: 'Try **Pon' });
		expect(container.querySelector('strong')).toBeNull();
		expect(container).toHaveTextContent('Try **Pon');

		await rerender({ text: 'Try **Ponyo**' });
		expect(container.querySelector('strong')).toHaveTextContent('Ponyo');
		expect(container).toHaveTextContent('Try Ponyo');
		expect(container).not.toHaveTextContent('*');
	});
});
