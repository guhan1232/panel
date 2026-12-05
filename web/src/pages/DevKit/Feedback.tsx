import { Alert } from '@heroui/react/alert'
import { Button } from '@heroui/react/button'
import { ProgressBar } from '@heroui/react/progress-bar'
import { Spinner } from '@heroui/react/spinner'
import { toast } from '@heroui/react/toast'
import { Section } from './Section'

export function Feedback() {
  return (
    <>
      <Section title="Feedback">
        <Button onPress={() => toast.success('操作成功')}>Success toast</Button>
        <Button variant="secondary" onPress={() => toast.info('提示信息')}>Info toast</Button>
        <Button variant="secondary" onPress={() => toast.warning('请注意')}>Warning toast</Button>
        <Button variant="danger" onPress={() => toast.danger('操作失败')}>Danger toast</Button>
        <Spinner color="accent" />
        <ProgressBar aria-label="Disk usage" className="w-64" value={64}>
          <ProgressBar.Track><ProgressBar.Fill /></ProgressBar.Track>
        </ProgressBar>
      </Section>

      <Section title="Alerts">
        <div className="w-full">
          <Alert status="accent">
            <Alert.Indicator />
            <Alert.Content>
              <Alert.Title>信息提示</Alert.Title>
              <Alert.Description>这是 HeroUI Alert 的强调状态。</Alert.Description>
            </Alert.Content>
          </Alert>
        </div>
        <div className="w-full">
          <Alert status="success">
            <Alert.Indicator />
            <Alert.Content>
              <Alert.Title>保存成功</Alert.Title>
              <Alert.Description>数据已经写入。</Alert.Description>
            </Alert.Content>
          </Alert>
        </div>
        <div className="w-full">
          <Alert status="danger">
            <Alert.Indicator />
            <Alert.Content>
              <Alert.Title>连接失败</Alert.Title>
              <Alert.Description>请检查网络后重试。</Alert.Description>
            </Alert.Content>
          </Alert>
        </div>
      </Section>
    </>
  )
}
