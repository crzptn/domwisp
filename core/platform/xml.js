const xmlEntities = {'&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;', '\t': '&#9;', '\n': '&#xA;', '\r': '&#xD;'}
const htmlVoid = new Set('area base basefont bgsound br col embed frame hr img input keygen link menuitem meta param source track wbr'.split(' '))

function xmlAttribute(value) {
  return value.replace(/[&<>"\t\n\r]/g, c => xmlEntities[c])
}

function xmlChildren(node, namespace) {
  let markup = ''
  for (let child = node.firstChild; child; child = child.nextSibling) markup += serializeXML(child, namespace)
  return markup
}

function serializeXML(node, namespace) {
  switch (node.nodeType) {
    case Node.DOCUMENT_NODE:
    case Node.DOCUMENT_FRAGMENT_NODE: return xmlChildren(node, namespace)
    case Node.DOCUMENT_TYPE_NODE: return '<!DOCTYPE ' + node.nodeName + '>'
    case Node.COMMENT_NODE: return '<!--' + node.data + '-->'
    case Node.TEXT_NODE: return node.data.replace(/[&<>]/g, c => xmlEntities[c])
  }
  const name = node.localName, ns = node.namespaceURI
  let tag = '<' + name
  if (ns !== namespace) tag += ' xmlns="' + xmlAttribute(ns || '') + '"'
  for (const key of node.getAttributeNames()) {
    if (key !== 'xmlns') tag += ' ' + key + '="' + xmlAttribute(node.getAttribute(key)) + '"'
  }
  if (!node.firstChild) {
    if (ns !== htmlNS) return tag + '/>'
    if (htmlVoid.has(name)) return tag + ' />'
  }
  const content = node instanceof HTMLTemplateElement ? node.content : node
  return tag + '>' + xmlChildren(content, ns) + '</' + name + '>'
}

class XMLSerializer {
  serializeToString(node) {
    if (node instanceof Attr) return xmlAttribute(node.value)
    nodeID(node)
    return serializeXML(node, null)
  }
}

class XMLDocument extends Document {}

class DOMParser {
  parseFromString(source, type) {
    type = String(type)
    if (!['text/html', 'text/xml', 'application/xml', 'application/xhtml+xml', 'image/svg+xml'].includes(type)) {
      throw new TypeError('Unsupported document type')
    }
    const root = wrap(host.parseDocument(String(source), type))
    Object.setPrototypeOf(root, type === 'text/html' ? Document.prototype : XMLDocument.prototype)
    Object.defineProperties(root, {
      contentType: {value: type}, readyState: {value: 'complete'},
      URL: {value: location.href}, documentURI: {value: location.href}
    })
    return root
  }
}
