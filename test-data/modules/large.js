class Bundle {
  describe() { return 'Loaded ' + this.size + ' MiB' }
}

export class LargeBundle extends Bundle {
  size = 2.5
  label = super.describe.bind(this)
}
