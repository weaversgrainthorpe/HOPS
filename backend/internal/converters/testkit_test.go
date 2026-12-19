package converters

// Conveniences only tests use, over the paths HOPS itself takes.

// ConvertFromHomer converts Homer config to HOPS format: the file is read once (ReadImport), and converted from
// that read (Homer).
func ConvertFromHomer(yamlData []byte) ([]byte, []Note, error) {
	f, err := ReadImport(yamlData)
	if err != nil {
		return nil, nil, err
	}
	return f.Homer()
}

// ConvertFromDashy converts Dashy config to HOPS format: the file is read once (ReadImport), and converted from
// that read (Dashy).
func ConvertFromDashy(yamlData []byte) ([]byte, []Note, error) {
	f, err := ReadImport(yamlData)
	if err != nil {
		return nil, nil, err
	}
	return f.Dashy()
}

// DetectFormat attempts to detect the dashboard format: the file is read once (ReadImport), its caps checked first.
func DetectFormat(data []byte) (string, error) {
	f, err := ReadImport(data)
	if err != nil {
		return "", err
	}
	return f.Format()
}
