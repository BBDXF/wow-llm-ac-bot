"""PyInstaller entry point (the package's own __main__ uses relative imports)."""
import sys

from wowvoice.cli import main

if __name__ == "__main__":
    sys.exit(main())
