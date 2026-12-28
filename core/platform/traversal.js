const NodeFilter = Object.freeze({
  SHOW_ALL: 0xffffffff, SHOW_ELEMENT: 1, SHOW_TEXT: 4, SHOW_COMMENT: 128,
  SHOW_DOCUMENT: 256, SHOW_DOCUMENT_TYPE: 512, SHOW_DOCUMENT_FRAGMENT: 1024,
  FILTER_ACCEPT: 1, FILTER_REJECT: 2, FILTER_SKIP: 3
})

function walkBranch(walker, node, child, sibling) {
  const parent = node?.parentNode
  while (node) {
    const match = walker.accept(node)
    if (match === NodeFilter.FILTER_ACCEPT) return walker.currentNode = node
    if (match === NodeFilter.FILTER_SKIP && node[child]) {
      node = node[child]
      continue
    }
    while (!node[sibling]) {
      node = node.parentNode
      if (!node || node === parent) return null
    }
    node = node[sibling]
  }
  return null
}

function walkSibling(walker, child, sibling) {
  for (let node = walker.currentNode; node && node !== walker.root;) {
    const match = walkBranch(walker, node[sibling], child, sibling)
    if (match) return match
    node = node.parentNode
    if (node && node !== walker.root && walker.accept(node) === NodeFilter.FILTER_ACCEPT) break
  }
  return null
}

function following(node, root, skipChildren = false) {
  if (!skipChildren && node.firstChild) return node.firstChild
  while (node && node !== root) {
    if (node.nextSibling) return node.nextSibling
    node = node.parentNode
  }
  return null
}

function preceding(node, root) {
  if (node === root) return null
  if (!node.previousSibling) return node.parentNode
  node = node.previousSibling
  while (node.lastChild) node = node.lastChild
  return node
}

class Traversal {
  constructor(root, whatToShow = NodeFilter.SHOW_ALL, filter = null) {
    nodeID(root)
    this.root = root
    this.whatToShow = whatToShow >>> 0
    this.filter = filter
  }
  accept(node) {
    if (this.active) throw new DOMException('Filter already active', 'InvalidStateError')
    if (!(this.whatToShow & (1 << (node.nodeType - 1)))) return NodeFilter.FILTER_SKIP
    if (!this.filter) return NodeFilter.FILTER_ACCEPT
    this.active = true
    try {
      const filter = this.filter
      return typeof filter === 'function' ? filter(node) : filter.acceptNode(node)
    } finally {
      this.active = false
    }
  }
}

class NodeIterator extends Traversal {
  constructor(root, mask, filter) {
    super(root, mask, filter)
    this.referenceNode = root
    this.pointerBeforeReferenceNode = true
  }
  move(forward) {
    const step = forward ? following : preceding
    let node = this.referenceNode
    if (this.pointerBeforeReferenceNode !== forward) node = step(node, this.root)
    while (node) {
      if (this.accept(node) === NodeFilter.FILTER_ACCEPT) {
        this.pointerBeforeReferenceNode = !forward
        return this.referenceNode = node
      }
      node = step(node, this.root)
    }
    return null
  }
  nextNode() { return this.move(true) }
  previousNode() { return this.move(false) }
  detach() {}
}

class TreeWalker extends Traversal {
  constructor(root, mask, filter) {
    super(root, mask, filter)
    this.currentNode = root
  }
  firstChild() { return walkBranch(this, this.currentNode.firstChild, 'firstChild', 'nextSibling') }
  lastChild() { return walkBranch(this, this.currentNode.lastChild, 'lastChild', 'previousSibling') }
  nextSibling() { return walkSibling(this, 'firstChild', 'nextSibling') }
  previousSibling() { return walkSibling(this, 'lastChild', 'previousSibling') }
  nextNode() {
    let node = following(this.currentNode, this.root)
    while (node) {
      const match = this.accept(node)
      if (match === NodeFilter.FILTER_ACCEPT) return this.currentNode = node
      node = following(node, this.root, match === NodeFilter.FILTER_REJECT)
    }
    return null
  }
  previousNode() {
    if (!this.previousSibling()) return this.parentNode()
    while (this.lastChild()) {}
    return this.currentNode
  }
  parentNode() {
    for (let node = this.currentNode; node && node !== this.root;) {
      node = node.parentNode
      if (node && this.accept(node) === NodeFilter.FILTER_ACCEPT) return this.currentNode = node
    }
    return null
  }
}
Document.prototype.createTreeWalker = (root, mask, filter) => new TreeWalker(root, mask, filter)
Document.prototype.createNodeIterator = (root, mask, filter) => new NodeIterator(root, mask, filter)
