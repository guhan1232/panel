import { useState } from 'react'
import { Avatar } from '@heroui/react/avatar'
import { Chip } from '@heroui/react/chip'
import { Pagination } from '@heroui/react/pagination'
import { Table } from '@heroui/react/table'
import { Tabs } from '@heroui/react/tabs'
import { Section } from './Section'

export function DataDisplay() {
  const [page, setPage] = useState(1)
  return (
    <>
      <Section title="Data display">
        <Chip>Default</Chip>
        <Chip color="accent">Accent</Chip>
        <Chip color="success">Success</Chip>
        <Chip color="warning">Warning</Chip>
        <Chip color="danger">Danger</Chip>
        <Avatar><Avatar.Fallback>UI</Avatar.Fallback></Avatar>
        <div className="w-full overflow-hidden rounded-lg border border-separator">
          <Table aria-label="Gallery table">
            <Table.ScrollContainer>
              <Table.Content>
                <Table.Header>
                  <Table.Column isRowHeader>名称</Table.Column>
                  <Table.Column>状态</Table.Column>
                  <Table.Column>数值</Table.Column>
                </Table.Header>
                <Table.Body>
                  <Table.Row>
                    <Table.Cell>CPU</Table.Cell>
                    <Table.Cell><Chip color="success">正常</Chip></Table.Cell>
                    <Table.Cell>42%</Table.Cell>
                  </Table.Row>
                  <Table.Row>
                    <Table.Cell>磁盘</Table.Cell>
                    <Table.Cell><Chip color="warning">警告</Chip></Table.Cell>
                    <Table.Cell>78%</Table.Cell>
                  </Table.Row>
                </Table.Body>
              </Table.Content>
            </Table.ScrollContainer>
          </Table>
        </div>
      </Section>

      <Section title="Pagination">
        <Pagination>
          <Pagination.Content>
            <Pagination.Item>
              <Pagination.Previous isDisabled={page === 1} onPress={() => setPage((value) => value - 1)}>
                <Pagination.PreviousIcon />上一页
              </Pagination.Previous>
            </Pagination.Item>
            {[1, 2, 3].map((value) => (
              <Pagination.Item key={value}>
                <Pagination.Link isActive={value === page} onPress={() => setPage(value)}>{value}</Pagination.Link>
              </Pagination.Item>
            ))}
            <Pagination.Item>
              <Pagination.Next isDisabled={page === 3} onPress={() => setPage((value) => value + 1)}>
                下一页<Pagination.NextIcon />
              </Pagination.Next>
            </Pagination.Item>
          </Pagination.Content>
        </Pagination>
      </Section>

      <Section title="Tabs">
        <Tabs className="w-full max-w-lg">
          <Tabs.ListContainer>
            <Tabs.List aria-label="Gallery tabs">
              <Tabs.Tab id="overview">概览<Tabs.Indicator /></Tabs.Tab>
              <Tabs.Tab id="logs">日志<Tabs.Indicator /></Tabs.Tab>
            </Tabs.List>
          </Tabs.ListContainer>
          <Tabs.Panel className="pt-4" id="overview">概览内容</Tabs.Panel>
          <Tabs.Panel className="pt-4" id="logs">日志内容</Tabs.Panel>
        </Tabs>
      </Section>
    </>
  )
}
