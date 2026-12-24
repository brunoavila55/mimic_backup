import { FileUp } from 'lucide-react'
import { useRef, useState } from 'react'
import { useUploads } from '../lib/uploads'
import { DevicePicker } from './device-picker'
import { Button, cx, Dialog, Field, inputClass } from './ui'

/** Name of the file made from pasted text. It says nothing about the device. */
export const PASTED = 'texto-colado.txt'

/** Sends the backup of one device as pasted text. Opened from a device, it also takes a file. */
export function BackupDialog({ deviceId = null, onClose }) {
  const { add } = useUploads()
  const [device, setDevice] = useState(deviceId)
  const [text, setText] = useState('')
  const input = useRef(null)
  const send = (file) => {
    add([file], { deviceId: device })
    onClose()
  }
  const submit = (e) => {
    e.preventDefault()
    send(new File([text], PASTED, { type: 'text/plain' }))
  }
  return (
    <Dialog
      wide
      title={deviceId ? 'Enviar backup' : 'Colar configuração'}
      onClose={onClose}
      footer={<><Button onClick={onClose}>Cancelar</Button><Button look="primary" type="submit" form="colar" disabled={!text.trim()}>Enviar texto</Button></>}
    >
      <form id="colar" onSubmit={submit} className="space-y-4">
        <Field label="Equipamento" optional hint="Se deixar vazio, o app reconhece pelo texto. Se não conseguir, ele pergunta.">
          {(p) => <DevicePicker {...p} value={device} onChange={setDevice} />}
        </Field>
        {deviceId && (
          <div>
            <Button icon={FileUp} onClick={() => input.current.click()}>Escolher arquivo .txt</Button>
            <input ref={input} type="file" hidden accept=".txt,.rsc,.cfg,.log,.conf,.backup,text/plain" onChange={(e) => e.target.files[0] && send(e.target.files[0])} />
          </div>
        )}
        <Field label={deviceId ? 'Ou cole a configuração' : 'Configuração'} hint="Cole a saída inteira de um equipamento só. No MikroTik, use /export. Na Huawei, display current-configuration.">
          {(p) => (
            // Spell checkers of some browsers send the text out, and there are passwords in it.
            <textarea {...p} value={text} onChange={(e) => setText(e.target.value)} rows={12} wrap="off" spellCheck={false} autoComplete="off" autoCorrect="off" autoCapitalize="off" data-gramm="false" className={cx(inputClass, 'h-auto! resize-y py-2 font-mono')} />
          )}
        </Field>
      </form>
    </Dialog>
  )
}
