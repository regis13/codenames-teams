import { createContext, useCallback, useContext, useRef, useState, type ReactNode } from 'react';
import Button from '@mui/material/Button';
import Dialog from '@mui/material/Dialog';
import DialogActions from '@mui/material/DialogActions';
import DialogContent from '@mui/material/DialogContent';
import DialogTitle from '@mui/material/DialogTitle';
import { useLang } from './lang';

export type Question = { title: string; text?: ReactNode; yes: string; danger?: boolean };
const ConfirmContext = createContext<(q: Question) => Promise<boolean>>(async () => false);
/** const confirm = useConfirm(); if (await confirm({ title, yes: 'Delete 12 words', danger: true })) … */
export const useConfirm = () => useContext(ConfirmContext);

export function ConfirmScope({ children }: { children: ReactNode }) {
  const { lang } = useLang();
  const [question, setQuestion] = useState<Question | null>(null);
  const [open, setOpen] = useState(false);
  const answer = useRef<(yes: boolean) => void>(() => {});
  const ask = useCallback((q: Question) => new Promise<boolean>((done) => {
    answer.current(false); // a second question closes the first one
    answer.current = done;
    setQuestion(q); setOpen(true);
  }), []);
  const close = (yes: boolean) => { setOpen(false); answer.current(yes); };
  return (
    <ConfirmContext.Provider value={ask}>
      {children}
      <Dialog open={open} onClose={() => close(false)} fullWidth maxWidth="xs">
        <DialogTitle>{question?.title}</DialogTitle>
        {question?.text && <DialogContent>{question.text}</DialogContent>}
        <DialogActions sx={{ flexWrap: 'wrap', gap: 1 }}>
          <Button variant="text" onClick={() => close(false)} autoFocus={question?.danger}>{lang === 'uk' ? 'Скасувати' : 'Отмена'}</Button>
          <Button color={question?.danger ? 'danger' : 'go'} onClick={() => close(true)} autoFocus={!question?.danger}>{question?.yes}</Button>
        </DialogActions>
      </Dialog>
    </ConfirmContext.Provider>
  );
}
