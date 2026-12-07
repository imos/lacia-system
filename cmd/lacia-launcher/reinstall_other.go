//go:build !windows

package main

// reinstall is the line that puts lacia back when no version starts.
const reinstall = "curl --proto '=https' --tlsv1.2 -fsSL https://raw.githubusercontent.com/imos/lacia-system/main/install.sh | sh"
