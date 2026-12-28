function nodeLength(node) {
  return node instanceof CharacterData ? node.length : node.childNodes.length
}
function boundary(node, offset) {
  nodeID(node)
  if (offset < 0 || offset > nodeLength(node)) throw new DOMException('Invalid offset', 'IndexSizeError')
}

class Range {
  constructor() {
    this.startContainer = this.endContainer = document
    this.startOffset = this.endOffset = 0
  }
  get collapsed() { return this.startContainer === this.endContainer && this.startOffset === this.endOffset }
  createContextualFragment(markup) {
    const start = this.startContainer
    const doc = start instanceof Document ? start : start.ownerDocument
    const context = start instanceof Element ? start : start.parentElement
    const holder = !context || context.tagName === 'HTML' ? doc.createElement('body') : context.cloneNode()
    holder.innerHTML = markup
    if (holder instanceof HTMLTemplateElement) return holder.content
    const fragment = doc.createDocumentFragment()
    while (holder.firstChild) fragment.appendChild(holder.firstChild)
    return fragment
  }
  get commonAncestorContainer() {
    let node = this.startContainer
    while (node && !node.contains(this.endContainer)) node = node.parentNode
    return node
  }
  setStart(node, offset) {
    boundary(node, offset)
    this.startContainer = node
    this.startOffset = offset
    if (!this.commonAncestorContainer || (this.endContainer === node && this.endOffset < offset)) this.collapse(true)
  }
  setEnd(node, offset) {
    boundary(node, offset)
    this.endContainer = node
    this.endOffset = offset
    if (!this.commonAncestorContainer || (this.startContainer === node && this.startOffset > offset)) this.collapse(false)
  }
  collapse(start = false) {
    if (start) {
      this.endContainer = this.startContainer
      this.endOffset = this.startOffset
    } else {
      this.startContainer = this.endContainer
      this.startOffset = this.endOffset
    }
  }
  selectNodeContents(node) {
    this.setStart(node, 0)
    this.setEnd(node, nodeLength(node))
  }
  selectNode(node) {
    const parent = node.parentNode
    if (!parent) throw new DOMException('No parent', 'InvalidNodeTypeError')
    const index = parent.childNodes.indexOf(node)
    this.setStart(parent, index)
    this.setEnd(parent, index + 1)
  }
  cloneRange() { return Object.assign(new Range(), this) }
  getBoundingClientRect() { return new DOMRect() }
  getClientRects() { return [] }
  toString() {
    const root = this.commonAncestorContainer
    if (!root || this.collapsed) return ''
    const text = node => node.nodeType === Node.COMMENT_NODE ? '' : node.textContent || ''
    function position(node, index) {
      let n = node instanceof Text ? index : node.childNodes.slice(0, index).reduce((sum, n) => sum + text(n).length, 0)
      for (; node !== root; node = node.parentNode) {
        for (let prev = node.previousSibling; prev; prev = prev.previousSibling) n += text(prev).length
      }
      return n
    }
    return text(root).slice(position(this.startContainer, this.startOffset), position(this.endContainer, this.endOffset))
  }
}

class Selection {
  constructor() { this.range = null }
  get anchorNode() { return this.range?.startContainer ?? null }
  get anchorOffset() { return this.range?.startOffset ?? 0 }
  get focusNode() { return this.range?.endContainer ?? null }
  get focusOffset() { return this.range?.endOffset ?? 0 }
  get isCollapsed() { return this.range?.collapsed ?? true }
  get rangeCount() { return this.range ? 1 : 0 }
  get type() { return this.range ? this.isCollapsed ? 'Caret' : 'Range' : 'None' }
  getRangeAt(i) {
    if (!this.range || i !== 0) throw new DOMException('No such range', 'IndexSizeError')
    return this.range
  }
  removeAllRanges() { this.range = null }
  empty() { this.removeAllRanges() }
  addRange(range) { if (!this.range) this.range = range }
  collapse(node, offset = 0) {
    if (node === null) return this.removeAllRanges()
    this.setBaseAndExtent(node, offset, node, offset)
  }
  setPosition(node, offset) { this.collapse(node, offset) }
  setBaseAndExtent(anchor, start, focus, end) {
    const range = new Range()
    range.setStart(anchor, start)
    range.setEnd(focus, end)
    this.range = range
  }
  selectAllChildren(node) { this.setBaseAndExtent(node, 0, node, nodeLength(node)) }
  toString() { return this.range?.toString() ?? '' }
}
const selection = new Selection()
globalThis.getSelection = () => selection
