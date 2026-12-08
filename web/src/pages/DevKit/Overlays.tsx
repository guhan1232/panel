import { AlertDialog } from '@heroui/react/alert-dialog'
import { Button } from '@heroui/react/button'
import { Dropdown } from '@heroui/react/dropdown'
import { Label } from '@heroui/react/label'
import { Modal } from '@heroui/react/modal'
import { toast } from '@heroui/react/toast'
import { Section } from './Section'

export function Overlays() {
  return (
    <Section title="Overlays">
      <Modal>
        <Button variant="secondary">Open modal</Button>
        <Modal.Backdrop>
          <Modal.Container>
            <Modal.Dialog className="sm:max-w-[420px]">
              <Modal.CloseTrigger className="absolute right-6 top-6" />
              <Modal.Header><Modal.Heading>Modal title</Modal.Heading></Modal.Header>
              <Modal.Body><p>HeroUI Modal content.</p></Modal.Body>
              <Modal.Footer><Button slot="close">关闭</Button></Modal.Footer>
            </Modal.Dialog>
          </Modal.Container>
        </Modal.Backdrop>
      </Modal>

      <AlertDialog>
        <Button variant="danger">Open alert</Button>
        <AlertDialog.Backdrop>
          <AlertDialog.Container>
            <AlertDialog.Dialog className="sm:max-w-[420px]">
              <AlertDialog.CloseTrigger className="absolute right-6 top-6" />
              <AlertDialog.Header>
                <AlertDialog.Icon status="danger" />
                <AlertDialog.Heading>确认删除？</AlertDialog.Heading>
              </AlertDialog.Header>
              <AlertDialog.Body><p>此操作不可撤销。</p></AlertDialog.Body>
              <AlertDialog.Footer>
                <Button slot="close" variant="tertiary">取消</Button>
                <Button slot="close" variant="danger">删除</Button>
              </AlertDialog.Footer>
            </AlertDialog.Dialog>
          </AlertDialog.Container>
        </AlertDialog.Backdrop>
      </AlertDialog>

      <Dropdown>
        <Button variant="secondary">Actions</Button>
        <Dropdown.Popover>
          <Dropdown.Menu onAction={(key) => toast.info(String(key))}>
            <Dropdown.Item id="new" textValue="New"><Label>New</Label></Dropdown.Item>
            <Dropdown.Item id="copy" textValue="Copy"><Label>Copy</Label></Dropdown.Item>
            <Dropdown.Item id="delete" textValue="Delete" variant="danger"><Label>Delete</Label></Dropdown.Item>
          </Dropdown.Menu>
        </Dropdown.Popover>
      </Dropdown>
    </Section>
  )
}
