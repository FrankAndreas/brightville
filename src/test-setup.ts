// jsdom 31.3 brought pointer capture, and refuses it for the made-up pointers of the tests ("No active pointer with the
// given id"). Without it the components do as before: they only use it where it exists.
if (typeof Element !== 'undefined') {
  for (const name of ['setPointerCapture', 'releasePointerCapture', 'hasPointerCapture']) {
    Reflect.deleteProperty(Element.prototype, name)
  }
}
