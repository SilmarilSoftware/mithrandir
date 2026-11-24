import { tv, type VariantProps } from 'tailwind-variants';

export const buttonVariants = tv({
	base: 'inline-flex shrink-0 items-center justify-center gap-2 rounded-md text-sm font-medium whitespace-nowrap transition-colors disabled:pointer-events-none disabled:opacity-50',
	variants: {
		variant: {
			primary: 'bg-primary text-primary-fg hover:bg-primary/90',
			secondary: 'bg-muted text-fg hover:bg-muted/70',
			outline: 'border bg-surface hover:bg-muted',
			ghost: 'hover:bg-muted',
			danger: 'bg-danger text-primary-fg hover:bg-danger/90'
		},
		size: { sm: 'h-8 px-3', md: 'h-9 px-4', icon: 'size-9' }
	},
	defaultVariants: { variant: 'primary', size: 'md' }
});

export type ButtonVariant = VariantProps<typeof buttonVariants>['variant'];
export type ButtonSize = VariantProps<typeof buttonVariants>['size'];
