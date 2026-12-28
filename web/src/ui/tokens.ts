// Colours and sizes of all our programs. A program uses the role, never the number.
export const color = {
  bg: '#1b1d22', bar: '#15171b', panel: '#25282f', control: '#353a45', controlHover: '#414856', field: '#14161a',
  line: '#3a3e48', edge: '#747b8b', text: '#e9e6e1', dim: '#a2a5ad',
  accent: '#f6c945', accentHover: '#ffd963', accentInk: '#221c05',
  go: '#26794a', goHover: '#2c8a55', danger: '#a32a2a', dangerHover: '#b93535', bad: '#ff9a8a', good: '#7fd6a2', info: '#8cc4f5',
} as const;
export const radius = { control: 8, panel: 12 } as const;
export const font = 'system-ui, -apple-system, "Segoe UI", Roboto, sans-serif';
