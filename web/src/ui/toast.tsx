import { createContext, useCallback, useContext, useState, type ReactNode } from 'react';
import Button from '@mui/material/Button';
import Snackbar from '@mui/material/Snackbar';

export type Toast = { text: string; action?: { label: string; run: () => void } };
const ToastContext = createContext<(t: Toast | string) => void>(() => {});
/** const toast = useToast(); toast('Saved') or toast({ text, action: { label: 'Undo', run } }) */
export const useToast = () => useContext(ToastContext);

export function ToastScope({ children }: { children: ReactNode }) {
  const [now, setNow] = useState<(Toast & { key: number }) | null>(null);
  const [open, setOpen] = useState(false);
  const show = useCallback((t: Toast | string) => {
    setNow((old) => ({ ...(typeof t === 'string' ? { text: t } : t), key: (old?.key ?? 0) + 1 }));
    setOpen(true);
  }, []);
  return (
    <ToastContext.Provider value={show}>
      {children}
      <Snackbar
        key={now?.key} open={open} message={now?.text} autoHideDuration={now?.action ? 10000 : 3500}
        onClose={(_, why) => { if (why !== 'clickaway') setOpen(false); }} anchorOrigin={{ vertical: 'bottom', horizontal: 'center' }}
        action={now?.action && <Button variant="text" sx={{ color: 'inherit', textDecoration: 'underline' }} onClick={() => { setOpen(false); now.action!.run(); }}>{now.action.label}</Button>}
      />
    </ToastContext.Provider>
  );
}
