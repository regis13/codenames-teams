import { createTheme } from '@mui/material/styles';
import { color, font, radius } from './tokens';

declare module '@mui/material/Button' {
  interface ButtonPropsColorOverrides { go: true; danger: true }
}
declare module '@mui/material/styles' {
  interface Palette { go: Palette['primary']; danger: Palette['primary'] }
  interface PaletteOptions { go?: PaletteOptions['primary']; danger?: PaletteOptions['primary'] }
}

const white = '#ffffff';

/** The one dark theme. Buttons: default = usual action, color="go" = the main action of the screen, color="danger" = deletes. */
export const theme = createTheme({
  spacing: 8,
  shape: { borderRadius: radius.control },
  palette: {
    mode: 'dark',
    primary: { main: color.accent, dark: color.accentHover, contrastText: color.accentInk },
    secondary: { main: color.control, dark: color.controlHover, contrastText: color.text },
    go: { main: color.go, dark: color.goHover, contrastText: white },
    danger: { main: color.danger, dark: color.dangerHover, contrastText: white },
    error: { main: color.bad },
    success: { main: color.good },
    info: { main: color.info },
    background: { default: color.bg, paper: color.panel },
    text: { primary: color.text, secondary: color.dim },
    divider: color.line,
  },
  typography: {
    fontFamily: font, fontSize: 14,
    h1: { fontSize: '1.75rem', fontWeight: 700 },
    h2: { fontSize: '1.25rem', fontWeight: 650 },
    h3: { fontSize: '1rem', fontWeight: 650 },
    body1: { fontSize: '1rem', lineHeight: 1.45 }, body2: { fontSize: '1rem', lineHeight: 1.45 },
    caption: { fontSize: '0.8125rem' },
    button: { fontSize: '1rem', fontWeight: 600, textTransform: 'none' },
  },
  components: {
    MuiCssBaseline: {
      styleOverrides: {
        body: { minHeight: '100dvh' },
        ':focus-visible': { outline: `3px solid ${color.accent}`, outlineOffset: 2 },
        '@media (prefers-reduced-motion: reduce)': { '*, *::before, *::after': { transition: 'none !important', animation: 'none !important' } },
      },
    },
    MuiPaper: { styleOverrides: { root: { backgroundImage: 'none' }, rounded: { borderRadius: radius.panel }, outlined: { borderColor: color.line } } },
    MuiButtonBase: { defaultProps: { disableRipple: true } },
    MuiButton: {
      defaultProps: { variant: 'contained', color: 'secondary', disableElevation: true },
      styleOverrides: {
        root: { minHeight: 40, '@media (pointer: coarse)': { minHeight: 44 } },
        contained: { border: '1px solid transparent', variants: [{ props: { color: 'secondary' }, style: { borderColor: color.edge } }] },
        outlined: { borderColor: color.edge, color: color.text },
        text: { color: color.text },
      },
    },
    MuiIconButton: { styleOverrides: { root: { color: 'inherit', borderRadius: radius.control, '@media (pointer: coarse)': { minWidth: 44, minHeight: 44 } } } },
    MuiToggleButton: {
      styleOverrides: {
        root: {
          borderColor: color.edge, color: color.text, padding: '6px 14px', fontSize: '0.9375rem', '@media (pointer: coarse)': { minHeight: 44 },
          '&.Mui-selected, &.Mui-selected:hover': { backgroundColor: color.accent, color: color.accentInk },
          '&.Mui-selected.Mui-disabled': { backgroundColor: color.accent, color: color.accentInk },
        },
      },
    },
    MuiOutlinedInput: {
      styleOverrides: { root: { backgroundColor: color.field, '&:not(.Mui-focused):not(.Mui-error) .MuiOutlinedInput-notchedOutline': { borderColor: color.edge } } },
    },
    MuiTextField: { defaultProps: { size: 'small' } },
    MuiSelect: { defaultProps: { size: 'small' } },
    MuiCheckbox: { styleOverrides: { root: { color: color.edge } } },
    MuiLink: { styleOverrides: { root: { color: color.accent } } },
    MuiTooltip: { defaultProps: { arrow: true, enterDelay: 400 }, styleOverrides: { tooltip: { fontSize: '0.8125rem', backgroundColor: '#000' }, arrow: { color: '#000' } } },
    MuiTableCell: { styleOverrides: { root: { borderColor: color.line }, head: { color: color.dim, fontWeight: 600 } } },
    MuiSnackbarContent: { styleOverrides: { root: { backgroundColor: color.accent, color: color.accentInk, fontWeight: 600, fontSize: '1rem' } } },
  },
});
