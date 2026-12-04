/**
 * 浮层定位 + 开关/销毁的统一实现，供 Dropdown / Tooltip / Popover / Popconfirm 共用。
 *
 * · 浮层通过 <Teleport to="body"> 渲染到 body，用 position:fixed（.ui-float）跟随触发器
 * · 打开时注册、关闭/卸载时移除全部 document / window 监听，绝不泄漏
 */
import { computed, nextTick, onBeforeUnmount, ref, type ComputedRef, type Ref } from 'vue'

export type FloatPlacement =
  | 'top'
  | 'bottom'
  | 'left'
  | 'right'
  | 'topLeft'
  | 'topRight'
  | 'bottomLeft'
  | 'bottomRight'

export interface UseFloatOptions {
  /** 当前方位（用 getter 保持响应式） */
  placement: () => FloatPlacement
  /** 与触发器的间距 */
  offset?: () => number
  /** 点击浮层内部后是否关闭（例如下拉菜单项） */
  closeOnInsideClick?: () => boolean
  /** 纵向空间不足时自动在 top/bottom 间翻转；纯提示类浮层（Tooltip）用，避免被夹回视口后盖住触发器 */
  autoFlip?: () => boolean
  onOpenChange?: (open: boolean) => void
}

export interface FloatApi {
  visible: Ref<boolean>
  triggerRef: Ref<HTMLElement | null>
  floatRef: Ref<HTMLElement | null>
  floatStyle: ComputedRef<Record<string, string>>
  open: () => void
  close: () => void
  toggle: () => void
  update: () => void
  onFloatClick: () => void
}

const EDGE = 8

export function useFloat(options: UseFloatOptions): FloatApi {
  const visible = ref(false)
  const placed = ref(false)
  const triggerRef = ref<HTMLElement | null>(null)
  const floatRef = ref<HTMLElement | null>(null)
  const pos = ref({ left: 0, top: 0 })

  function update(): void {
    if (!visible.value) return
    const trigger = triggerRef.value
    const float = floatRef.value
    if (!trigger || !float) return
    const t = trigger.getBoundingClientRect()
    const f = float.getBoundingClientRect()
    const vw = document.documentElement.clientWidth || window.innerWidth
    const vh = document.documentElement.clientHeight || window.innerHeight
    const off = options.offset ? options.offset() : 8
    let p = options.placement()

    // 触发器贴近视口上/下边缘时翻转方位，防止浮层被夹回视口后正好压在触发器上
    if (options.autoFlip?.()) {
      const fitsAbove = t.top - f.height - off >= EDGE
      const fitsBelow = vh - t.bottom - f.height - off >= EDGE
      if (p.startsWith('top') && !fitsAbove && fitsBelow) {
        p = p.replace('top', 'bottom') as FloatPlacement
      } else if (p.startsWith('bottom') && !fitsBelow && fitsAbove) {
        p = p.replace('bottom', 'top') as FloatPlacement
      }
    }

    let left = 0
    let top = 0
    switch (p) {
      case 'top':
        left = t.left + t.width / 2 - f.width / 2
        top = t.top - f.height - off
        break
      case 'bottom':
        left = t.left + t.width / 2 - f.width / 2
        top = t.bottom + off
        break
      case 'left':
        left = t.left - f.width - off
        top = t.top + t.height / 2 - f.height / 2
        break
      case 'right':
        left = t.right + off
        top = t.top + t.height / 2 - f.height / 2
        break
      case 'topLeft':
        left = t.left
        top = t.top - f.height - off
        break
      case 'topRight':
        left = t.right - f.width
        top = t.top - f.height - off
        break
      case 'bottomRight':
        left = t.right - f.width
        top = t.bottom + off
        break
      case 'bottomLeft':
      default:
        left = t.left
        top = t.bottom + off
        break
    }

    // 夹在视口内，避免贴边被裁
    const maxLeft = Math.max(EDGE, vw - f.width - EDGE)
    const maxTop = Math.max(EDGE, vh - f.height - EDGE)
    left = Math.min(Math.max(left, EDGE), maxLeft)
    top = Math.min(Math.max(top, EDGE), maxTop)

    pos.value = { left: Math.round(left), top: Math.round(top) }
    placed.value = true
  }

  function onPointerDown(e: PointerEvent): void {
    const target = e.target as Node | null
    if (!target) return
    if (triggerRef.value?.contains(target)) return
    if (floatRef.value?.contains(target)) return
    close()
  }

  function onKeydown(e: KeyboardEvent): void {
    if (e.key === 'Escape') close()
  }

  function onReposition(): void {
    update()
  }

  function attach(): void {
    document.addEventListener('pointerdown', onPointerDown, true)
    document.addEventListener('keydown', onKeydown, true)
    window.addEventListener('scroll', onReposition, true)
    window.addEventListener('resize', onReposition)
  }

  function detach(): void {
    document.removeEventListener('pointerdown', onPointerDown, true)
    document.removeEventListener('keydown', onKeydown, true)
    window.removeEventListener('scroll', onReposition, true)
    window.removeEventListener('resize', onReposition)
  }

  function open(): void {
    if (visible.value) return
    visible.value = true
    placed.value = false
    attach()
    options.onOpenChange?.(true)
    void nextTick(update)
  }

  function close(): void {
    if (!visible.value) return
    visible.value = false
    detach()
    options.onOpenChange?.(false)
  }

  function toggle(): void {
    if (visible.value) close()
    else open()
  }

  function onFloatClick(): void {
    if (options.closeOnInsideClick?.()) close()
  }

  onBeforeUnmount(() => {
    detach()
    visible.value = false
  })

  const floatStyle = computed<Record<string, string>>(() => ({
    left: `${pos.value.left}px`,
    top: `${pos.value.top}px`,
    // 尚未测量完成前先隐藏，避免在 (0,0) 闪一下
    visibility: placed.value ? 'visible' : 'hidden'
  }))

  return { visible, triggerRef, floatRef, floatStyle, open, close, toggle, update, onFloatClick }
}
