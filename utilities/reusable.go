package utilities

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"

	"html/template"
	"io"
	"log"
	"math"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/FuturaInsTech/GoLifeLib/initializers"
	"github.com/FuturaInsTech/GoLifeLib/models"
	"github.com/FuturaInsTech/GoLifeLib/paramTypes"
	"github.com/SebastiaanKlippert/go-wkhtmltopdf"
	"github.com/valyala/fasthttp"
	"gopkg.in/gomail.v2"
	"gorm.io/gorm"
)

func FormatIndianNumber(amount float64) string {
	// Convert float to string with 2 decimal places
	formatted := fmt.Sprintf("%.2f", amount)

	// Split into whole and decimal parts
	parts := strings.Split(formatted, ".")
	whole := parts[0]
	decimal := parts[1]

	// Apply Indian grouping to the whole part
	n := len(whole)
	if n <= 3 {
		return whole + "." + decimal // No formatting needed for small numbers
	}

	// Last three digits remain unchanged, process the rest
	indianFormatted := whole[n-3:] // Take last 3 digits
	whole = whole[:n-3]            // Remaining digits

	// Insert commas every two digits from the right
	for len(whole) > 2 {
		indianFormatted = whole[len(whole)-2:] + "," + indianFormatted
		whole = whole[:len(whole)-2]
	}

	// Append the remaining part
	if len(whole) > 0 {
		indianFormatted = whole + "," + indianFormatted
	}

	return indianFormatted + "." + decimal
}

func ConvertYYYYMMDD(inputDate string) (string, error) {
	iDate, err := time.Parse("20060102", inputDate)
	if err != nil {
		return "", err
	}
	outputDateStr := iDate.Format("02/01/2006")

	return outputDateStr, nil
}

func CreateFuncMap() template.FuncMap {
	return template.FuncMap{
		// NOTE:
		// The existing gohtml files generated used formatNumber as key.
		// As the impact is HIGH retain the key to be the same though it calls formatValue.
		// After gohtml generator is changed from formatNumber to formatValue,
		// and existing gohtml files are also corrected,
		// this key shall also be changed as formatValue.
		"formatNumber": formatValue,
		"contains":     strings.Contains, // <C>.<Field> STR.text.</C> Tag
		"eq": func(a, b interface{}) bool { // <E>.<Field> STR.text..</E> Tag
			return fmt.Sprintf("%v", a) == fmt.Sprintf("%v", b)
		},
		"ne": func(a, b interface{}) bool { // <N>.<Field> STR.text..</N> Tag
			return fmt.Sprintf("%v", a) != fmt.Sprintf("%v", b)
		},
		"in": func(val interface{}, options ...interface{}) bool { // <I>.<Field> [S T R].text..</I> Tag
			valStr := fmt.Sprintf("%v", val)
			for _, opt := range options {
				if valStr == fmt.Sprintf("%v", opt) {
					return true
				}
			}
			return false
		},
		"out": func(val string, options ...interface{}) bool { // <O>.<Field> [S T R].text...</O> Tag
			valStr := fmt.Sprintf("%v", val)
			for _, opt := range options {
				if valStr == fmt.Sprintf("%v", opt) {
					return false
				}
			}
			return true
		},
	}
}

func formatNumber(value interface{}, fds string) (interface{}, error) {
	integralpart := ""
	decimalpart := ""
	famt := ""
	famount := ""
	decimallen, _ := strconv.Atoi(string(fds[1]))
	if _, ok := value.(float64); ok {
		famt = strconv.FormatFloat(value.(float64), 'f', decimallen, 64) // Format float64 with d decimal places
	}
	if _, ok := value.(int); ok {
		famt = strconv.FormatFloat(float64(value.(int)), 'f', decimallen, 64) // Format float64 with d decimal places
	}
	if _, ok := value.(string); ok {
		famt = value.(string)
	}
	parts := strings.Split(famt, ".")

	switch fds[0] {
	case 'a', 'A':
		integralpart = formatInteger(parts[0], fds[0])
	case 'c', 'C':
		integralpart = formatInteger(parts[0], fds[0])
	case 'd', 'D':
		integralpart = parts[0]
	default:
		integralpart = parts[0]
	}

	if len(parts) > 1 {
		decimalpart = formatDecimal(parts[1], fds[1])
		famount = integralpart + decimalpart
	} else {
		famount = integralpart
	}
	return fmt.Sprintf("%s", famount), nil // Format float64 with 2 decimal places and comma separators
}

/****************************************************************************************************/
// Helper functions and function to return table html contents for a json data to update in out file.

func escapeHTML(s string) string {
	replacer := strings.NewReplacer(
		"&", "&amp;",
		"<", "&lt;",
		">", "&gt;",
		`"`, "&#34;",
		"'", "&#39;",
	)
	return replacer.Replace(s)
}

// formatValue is to determine which formatting function to call
// func formatValue(value interface{}, fds string) error {
func formatValue(value interface{}, fds string) (interface{}, error) {

	fds = strings.TrimSpace(fds)

	if fds == "" {
		return "", fmt.Errorf("format string cannot be empty")
	}

	switch fds[0] {

	case 'a', 'A',
		'c', 'C',
		'd', 'D':

		result, _ := formatNumber(value, fds)
		return result, nil

	case 't', 'T':

		// Table processing is handled separately
		// after the field name is identified.
		return value, nil

	default:
		return "", fmt.Errorf("Incorrect Format Type - %q", fds)
	}
}

// This Function has to be used when an email is trigger through communication (Online)
func EmailTrigger(icommuncation models.Communication, itempName string, pdfData []byte, txn *gorm.DB) error {

	var client models.Client
	result := txn.First(&client, "id = ?", icommuncation.ClientID)
	if result.Error != nil {
		return fmt.Errorf("failed to read Client")
	}

	if icommuncation.EmailAllowed == "Y" {
		sender := icommuncation.CompanyEmail
		var p0033data paramTypes.P0033Data
		var extradatap0033 paramTypes.Extradata = &p0033data
		err := GetItemD(int(icommuncation.CompanyID), "P0033", itempName, icommuncation.EffectiveDate, &extradatap0033)
		if err != nil {
			return err
		}
		receiver := client.ClientEmail
		password := p0033data.SenderPassword
		smtpServer := p0033data.SMTPServer
		smtpPort := p0033data.SMTPPort
		emailBody := p0033data.Body
		m := gomail.NewMessage()
		m.SetHeader("From", sender)
		m.SetHeader("To", receiver)
		m.SetHeader("Subject", p0033data.Subject)
		m.SetBody("text/plain", emailBody)
		iDateTime := time.Now().Format("20060102150405")

		m.Attach(icommuncation.TemplateName+"_"+fmt.Sprint(icommuncation.ClientID)+"_"+fmt.Sprint(icommuncation.PolicyID)+"_"+iDateTime+".pdf", gomail.SetCopyFunc(func(w io.Writer) error {
			_, err := w.Write(pdfData)
			return err
		}))

		// Following Lines are commented.  We have made it as as async
		// d := gomail.NewDialer(smtpServer, smtpPort, sender, password)
		// d.SSL = true

		// if err := d.DialAndSend(m); err != nil {
		// 	log.Printf("Failed to send email: %v", err)
		// 	return err
		// }

		// Configure SMTP dialer
		d := gomail.NewDialer(smtpServer, smtpPort, sender, password)
		d.SSL = true      // Enables SSL
		d.TLSConfig = nil // Use default TLS settings

		// Send email asynchronously with proper logging
		go func() {
			sendStart := time.Now()
			if err := d.DialAndSend(m); err != nil {
				log.Printf("Failed to send email: %v", err)
			} else {
				log.Printf("Email sent successfully to %s (CC: %s, BCC: %s) in %v",
					receiver, "", "", time.Since(sendStart))
			}
		}()

		log.Println("Email sent successfully with attachment via office SMTP")
		return nil
	}
	return nil
}

// This Function has to be used when  an email is triggered through communication.  Especially fpr Batch
func EmailTriggerN(icommunication models.Communication, pdfData []byte, txn *gorm.DB) error {
	var client models.Client
	result := txn.First(&client, "id = ?", icommunication.ClientID)
	if result.Error != nil {
		return fmt.Errorf("failed to read Client")
	}
	if client.ClientEmail == "" {
		return fmt.Errorf("Email is not Found")
	}

	iTemplate := icommunication.TemplateName
	var p0033data paramTypes.P0033Data
	var extradatap0033 paramTypes.Extradata = &p0033data
	err := GetItemD(int(icommunication.CompanyID), "P0033", iTemplate, icommunication.EffectiveDate, &extradatap0033)
	if err != nil {
		return err
	}

	sender := icommunication.CompanyEmail
	receiver := client.ClientEmail
	password := p0033data.SenderPassword
	smtpServer := p0033data.SMTPServer
	smtpPort := p0033data.SMTPPort
	emailBody := p0033data.Body
	iDateTime := time.Now().Format("20060102150405")
	fileName := fmt.Sprintf("%s_%s.pdf", icommunication.TemplateName, iDateTime)

	// Send email asynchronously
	go func() {
		m := gomail.NewMessage()
		m.SetHeader("From", sender)
		m.SetHeader("To", receiver)
		m.SetHeader("Subject", p0033data.Subject)
		m.SetBody("text/plain", emailBody)

		// Attach PDF file
		m.Attach(fileName, gomail.SetCopyFunc(func(w io.Writer) error {
			_, err := w.Write(pdfData)
			return err
		}))

		d := gomail.NewDialer(smtpServer, smtpPort, sender, password)
		d.SSL = true

		sendStart := time.Now()
		if err := d.DialAndSend(m); err != nil {
			log.Printf("Failed to send email: %v", err)
		} else {
			log.Printf("Email sent successfully to %s in %v", receiver, time.Since(sendStart))
		}
	}()

	// Send Agent Email asynchronously if allowed
	if icommunication.AgentEmailAllowed == "Y" {
		var agntenq models.Agency
		result := txn.First(&agntenq, "id = ?", icommunication.AgencyID)
		if result.Error != nil {
			return fmt.Errorf("failed to read Agency")
		}
		var agclient models.Client
		result = txn.First(&agclient, "id = ?", agntenq.ClientID)
		if result.Error != nil {
			return fmt.Errorf("failed to read Client")
		}

		if agclient.ClientEmail != "" {
			go func() {
				agentReceiver := agclient.ClientEmail
				iName := GetName(client.CompanyID, client.ID)
				agentEmailBody := fmt.Sprintf(
					"Hi Sir/Madam,\n\nFollowing Email was sent to your Customer %d %s\n\n"+
						"I am from Futura Instech..\n\nThank you!",
					client.ID, iName,
				)

				m := gomail.NewMessage()
				m.SetHeader("From", sender)
				m.SetHeader("To", agentReceiver)
				m.SetHeader("Subject", "Mail Sent to Your Customer")
				m.SetBody("text/plain", agentEmailBody)

				d := gomail.NewDialer(smtpServer, smtpPort, sender, password)
				d.SSL = true

				sendStart := time.Now()
				if err := d.DialAndSend(m); err != nil {
					log.Printf("Failed to send email to Agent: %v", err)
				} else {
					log.Printf("Email sent successfully to agent %s in %v", agentReceiver, time.Since(sendStart))
				}
			}()
		}
	}

	log.Println("Email sent successfully with attachment via office SMTP")
	return nil
}

// This function has to be used when an email is triggered with out Communication. Especially for Batch Reports
func EmailTriggerforReport(iCompany uint, iReference uint, iClient uint, iEmail string, iEffDate string, itempName string, pdfData []byte, txn *gorm.DB) error {

	var p0033data paramTypes.P0033Data
	var extradatap0033 paramTypes.Extradata = &p0033data
	err := GetItemD(int(iCompany), "P0033", itempName, iEffDate, &extradatap0033)
	if err != nil {
		return err
	}

	sender := p0033data.CompanyEmail
	receiver := iEmail
	password := p0033data.SenderPassword
	smtpServer := p0033data.SMTPServer
	smtpPort := p0033data.SMTPPort

	emailBody := p0033data.Body
	m := gomail.NewMessage()
	m.SetHeader("From", sender)
	m.SetHeader("To", receiver)
	m.SetHeader("Subject", p0033data.Subject)
	m.SetBody("text/plain", emailBody)
	iTime := time.Now().Format("20060102150405")
	iClientnumstr := strconv.Itoa(int(iClient))

	m.Attach(itempName+iClientnumstr+iTime+".pdf", gomail.SetCopyFunc(func(w io.Writer) error {
		_, err := w.Write(pdfData)
		return err
	}))

	// Configure SMTP dialer
	d := gomail.NewDialer(smtpServer, smtpPort, sender, password)
	d.SSL = true      // Enables SSL
	d.TLSConfig = nil // Use default TLS settings

	// Send email asynchronously with proper logging
	sendStart := time.Now()
	go func() {
		if err := d.DialAndSend(m); err != nil {
			log.Printf("Failed to send email: %v", err)
		} else {
			log.Printf("Email sent successfully to %s (CC: %s, BCC: %s) in %v",
				receiver, "", "", time.Since(sendStart))
		}
	}()
	log.Printf("EmailTrigger function executed in %v", time.Since(sendStart))
	return nil
}

func formatInteger(famt string, ctype byte) string {
	// Handle the Indian and Western numbering formats
	n := len(famt)
	if n <= 3 {
		// No formatting needed for numbers with 3 or fewer digits
		return famt
	}

	// Format the first three digits (thousands)
	result := famt[n-3:]

	if ctype == 'a' || ctype == 'A' {
		// Format the remaining digits in groups of two (lakhs, crores, etc.)
		for i := n - 3; i > 0; i -= 2 {
			start := i - 2
			if start < 0 {
				start = 0
			}
			result = famt[start:i] + "," + result
		}
	}
	if ctype == 'c' || ctype == 'C' {
		// Format the remaining digits in groups of three (millions, billions, etc.)
		for i := n - 3; i > 0; i -= 3 {
			start := i - 3
			if start < 0 {
				start = 0
			}
			result = famt[start:i] + "," + result
		}
	}

	// Return the formatted integer
	return result
}

func formatDecimal(famt string, ctype byte) string {
	decimalpart := ""
	decimallen, _ := strconv.Atoi(string(ctype))
	//damt, _ := strconv.Atoi(string(famt))
	var decimalFloat float64 = 0
	if decimallen == 0 {
		decimalFloat, _ = strconv.ParseFloat("0."+"0", 64)
	} else {
		decimalFloat, _ = strconv.ParseFloat("0."+string(famt), 64)
	}
	if decimallen == 0 {
		return decimalpart
	} else {
		formatString := fmt.Sprintf("%%.%df", decimallen) // Generate format string
		decimalpart = fmt.Sprintf(formatString, decimalFloat)
		decimalpart = decimalpart[1:] // Remove the leading "0"
		return decimalpart
	}
}

func MoveFile(sourcePath, destPath string) error {
	sourceFile, err := os.Open(sourcePath)
	if err != nil {
		return fmt.Errorf("error opening source file: %w", err)
	}
	defer sourceFile.Close()

	destFile, err := os.Create(destPath)
	if err != nil {
		return fmt.Errorf("error creating destination file: %w", err)
	}
	defer destFile.Close()

	// Copy file content
	if _, err := io.Copy(destFile, sourceFile); err != nil {
		return fmt.Errorf("error copying file: %w", err)
	}

	// Remove the original file after copying
	if err := os.Remove(sourcePath); err != nil {
		return fmt.Errorf("error deleting source file: %w", err)
	}

	return nil
}

// GetReportforOnline creates pdf outputs WITHOUT headers and footers
func GetReportforOnline(icommuncation models.Communication, itempName string, txn *gorm.DB) error {
	defaultpath := os.Getenv("REPORTPDF_SAVE_PATH")
	parts := strings.Split(icommuncation.TemplatePath, "/")
	templateFile := parts[len(parts)-1] // Extract gohtml file name

	imgFolder := strings.TrimSuffix(templateFile, "."+strings.Split(templateFile, ".")[1])

	remainingPath := strings.Join(parts[:len(parts)-1], "/")
	absolutePath, err := filepath.Abs(remainingPath)
	if err != nil {
		return fmt.Errorf("error getting absolute path: %w", err)
	}

	iPath := filepath.Join(absolutePath, "static")
	imPath := filepath.Join(iPath, imgFolder)

	imagePath := strings.ReplaceAll(imPath, "\\", "/")

	// Ensure ExtractedData is initialized
	if icommuncation.ExtractedData == nil {
		icommuncation.ExtractedData = make(map[string]interface{})
	}
	icommuncation.ExtractedData["Img"] = imagePath

	// Parse and execute template
	funcMap := CreateFuncMap()
	tmpl, err := template.New(templateFile).Funcs(funcMap).ParseFiles(icommuncation.TemplatePath)
	if err != nil {
		return fmt.Errorf("error loading template: %w", err)
	}

	var buf bytes.Buffer
	err = tmpl.Execute(&buf, icommuncation.ExtractedData)
	if err != nil {
		return fmt.Errorf("error executing template: %w", err)
	}

	// Create PDF from the template execution output
	r := NewRequestPdf(buf.String())
	pdffileName := fmt.Sprintf("%s_%d_%d_%s.pdf", icommuncation.TemplateName, icommuncation.ClientID, icommuncation.PolicyID, time.Now().Format("20060102150405"))

	var pdfBuf bytes.Buffer
	success, err := r.GeneratePDFP(&pdfBuf, icommuncation.CompanyID, icommuncation.ClientID, txn)
	if err != nil || !success {
		return fmt.Errorf("error generating PDF: %w", err)
	}

	// Save the PDF to the file system if needed
	comFileName := filepath.Join(defaultpath, pdffileName)
	if icommuncation.PDFPath != "" {
		comFileName = filepath.Join(icommuncation.PDFPath, pdffileName)
	}
	comFileName = filepath.ToSlash(filepath.Clean(comFileName))

	err = os.WriteFile(comFileName, pdfBuf.Bytes(), 0644)
	if err != nil {
		return fmt.Errorf("error saving PDF: %w", err)
	}

	// Send email if allowed
	if icommuncation.EmailAllowed == "Y" {
		err = EmailTrigger(icommuncation, itempName, pdfBuf.Bytes(), txn)
		if err != nil {
			return fmt.Errorf("error sending email: %w", err)
		}
	}

	// Return the generated PDF buffer
	return nil
}

func NewRequestPdf(body string) *RequestPdf {
	return &RequestPdf{
		body: body,
	}
}

type RequestPdf struct {
	body string
}

// parsing template function
func (r *RequestPdf) ParseTemplate(templateFileName string, data interface{}) error {

	t, err := template.ParseFiles(templateFileName)
	if err != nil {
		return err
	}
	buf := new(bytes.Buffer)
	if err = t.Execute(buf, data); err != nil {
		return err
	}
	r.body = buf.String()

	return nil
}

func (r *RequestPdf) GeneratePDFP(inputFile io.Writer, iUserco uint, iClientid uint, txn *gorm.DB) (bool, error) {

	opassword := "FuturaInsTech"
	var clntenq models.Client
	ipassword := ""

	result := txn.First(&clntenq, "company_id = ? and id = ?", iUserco, iClientid)
	// In case no record found, use owner password as user password
	if result.RowsAffected == 0 {
		ipassword = opassword
	} else {
		ipassword = strconv.Itoa(int(iClientid)) + clntenq.ClientMobile
	}
	// Step 1: Generate the PDF
	pdfg, err := wkhtmltopdf.NewPDFGenerator()
	if err != nil {
		return false, fmt.Errorf("failed to create PDF generator: %w", err)
	}

	page := wkhtmltopdf.NewPageReader(strings.NewReader(r.body))
	page.EnableLocalFileAccess.Set(true)
	pdfg.AddPage(page)
	pdfg.PageSize.Set(wkhtmltopdf.PageSizeA4)
	pdfg.Dpi.Set(300)

	// Save to temporary file
	tempFile := "temp.pdf"
	outFile, err := os.Create(tempFile)
	if err != nil {
		return false, fmt.Errorf("failed to create temp PDF file: %w", err)
	}
	defer outFile.Close()

	pdfg.SetOutput(outFile)
	err = pdfg.Create()
	if err != nil {
		return false, fmt.Errorf("PDF generation failed: %w", err)
	}

	// Step 2: Protect the PDF using Python script
	protectedFile := "protected.pdf"
	err = EncryptPDF(tempFile, protectedFile, ipassword, opassword)
	if err != nil {
		return false, fmt.Errorf("failed to protect PDF: %w", err)
	}

	// Step 3: Write the password-protected PDF to the writer
	protectedData, err := os.ReadFile(protectedFile)
	if err != nil {
		return false, fmt.Errorf("failed to read protected PDF: %w", err)
	}
	_, err = inputFile.Write(protectedData)
	if err != nil {
		return false, fmt.Errorf("failed to write protected PDF to output: %w", err)
	}

	// Cleanup temporary files
	os.Remove(tempFile)
	os.Remove(protectedFile)

	return true, nil
}

// end of GetReportforOnline

// GetReportforOnlineV3 creates pdf outputs WITH headers and footers
func GetReportforOnlineV3(icommunication models.Communication, itempName string, txn *gorm.DB) error {
	defaultpath := os.Getenv("PDF_SAVE_PATH")
	parts := strings.Split(icommunication.TemplatePath, "/")
	templateFile := parts[len(parts)-1]
	imgFolder := strings.TrimSuffix(templateFile, "."+strings.Split(templateFile, ".")[1])
	remainingPath := strings.Join(parts[:len(parts)-1], "/")
	absolutePath, err := filepath.Abs(remainingPath)
	if err != nil {
		return fmt.Errorf("error getting absolute path: %w", err)
	}

	staticPath := filepath.Join(absolutePath, "static", imgFolder)
	staticPath = filepath.ToSlash(staticPath)
	//staticPath = "file:///" + strings.ReplaceAll(staticPath, " ", "%20")
	staticPath = toFileURL(staticPath)

	if icommunication.ExtractedData == nil {
		icommunication.ExtractedData = make(map[string]interface{})
	}
	icommunication.ExtractedData["Img"] = staticPath

	basePath := strings.TrimSuffix(templateFile, ".gohtml")
	templateFileWithPath := filepath.Join(remainingPath, templateFile)
	templateFileWithHeaderPath := filepath.Join(remainingPath, basePath+"-h.gohtml")
	templateFileWithFooterPath := filepath.Join(remainingPath, basePath+"-f.gohtml")

	hFile := filepath.Base(strings.TrimSuffix(templateFileWithHeaderPath, ".gohtml"))
	fFile := filepath.Base(strings.TrimSuffix(templateFileWithFooterPath, ".gohtml"))
	iFile := filepath.Base(templateFileWithPath)

	cwdPath, _ := os.Getwd()
	iPath := filepath.Join(cwdPath, "reportTemplates", "static")
	imgPath := filepath.Join(iPath, iFile)
	imgHeaderPath := filepath.Join(iPath, hFile)
	imgFooterPath := filepath.Join(iPath, fFile)

	ifileContent, err := os.ReadFile(templateFileWithPath)
	if err != nil {
		return fmt.Errorf("error reading body template: %w", err)
	}
	hfileContent, err := os.ReadFile(templateFileWithHeaderPath)
	if err != nil {
		return fmt.Errorf("error reading header template: %w", err)
	}
	ffileContent, err := os.ReadFile(templateFileWithFooterPath)
	if err != nil {
		return fmt.Errorf("error reading footer template: %w", err)
	}

	bodyTpl := strings.ReplaceAll(string(ifileContent), "{{.Img}}", imgPath)
	headTpl := strings.ReplaceAll(string(hfileContent), "{{.Img}}", imgHeaderPath)
	footTpl := strings.ReplaceAll(string(ffileContent), "{{.Img}}", imgFooterPath)

	ioutFile := filepath.Join(defaultpath, iFile+"-outfile.html")
	houtFile := filepath.Join(defaultpath, hFile+"-outfile.html")
	foutFile := filepath.Join(defaultpath, fFile+"-outfile.html")

	tempHTMLFiles := []string{ioutFile, houtFile, foutFile}

	if err := createhtml(bodyTpl, icommunication.ExtractedData, ioutFile, ioutFile); err != nil {
		return fmt.Errorf("body HTML creation error: %w", err)
	}
	if err := createhtml(headTpl, icommunication.ExtractedData, houtFile, houtFile); err != nil {
		return fmt.Errorf("header HTML creation error: %w", err)
	}
	if err := createhtml(footTpl, icommunication.ExtractedData, foutFile, foutFile); err != nil {
		return fmt.Errorf("footer HTML creation error: %w", err)
	}

	houtFile = toFileURL(houtFile)
	foutFile = toFileURL(foutFile)

	var pdfBuf bytes.Buffer

	finalBody, _ := os.ReadFile(ioutFile)
	r := NewRequestPdfV3(string(finalBody), houtFile, foutFile)

	pdffileName := fmt.Sprintf("%s_%d_%d_%s.pdf", icommunication.TemplateName, icommunication.ClientID, icommunication.PolicyID, time.Now().Format("20060102150405"))

	success, err := r.GeneratePDFPV3(&pdfBuf, icommunication.CompanyID, icommunication.ClientID, txn)
	if err != nil || !success {
		return fmt.Errorf("error generating PDF: %w", err)
	}

	pdfFilePath := filepath.Join(defaultpath, pdffileName)
	if icommunication.PDFPath != "" {
		pdfFilePath = filepath.Join(icommunication.PDFPath, pdffileName)
	}

	pdfFilePath = filepath.ToSlash(filepath.Clean(pdfFilePath))
	if err := os.WriteFile(pdfFilePath, pdfBuf.Bytes(), 0644); err != nil {
		return fmt.Errorf("error saving PDF: %w", err)
	}

	if icommunication.EmailAllowed == "Y" {
		if err := EmailTriggerM(icommunication, pdfBuf.Bytes(), txn); err != nil {
			return fmt.Errorf("error sending email: %w", err)
		}
	}

	for _, file := range tempHTMLFiles {
		_ = os.Remove(file)
	}

	return nil
}

func toFileURL(path string) string {
	path = filepath.ToSlash(path)
	path = strings.ReplaceAll(path, " ", "%20")
	return "file:///" + path
}

func NewRequestPdfV3(body, headerFile, footerFile string) *RequestPdfV3 {
	return &RequestPdfV3{
		body:       body,
		HeaderFile: headerFile,
		FooterFile: footerFile,
	}
}

type RequestPdfV3 struct {
	body       string
	HeaderFile string
	FooterFile string
}

func (r *RequestPdfV3) GeneratePDFPV3(output io.Writer, iUserco, iClientid uint, txn *gorm.DB) (bool, error) {
	opassword := "FuturaInsTech"
	var clntenq models.Client
	ipassword := ""

	result := txn.First(&clntenq, "company_id = ? and id = ?", iUserco, iClientid)
	if result.RowsAffected == 0 {
		ipassword = opassword
	} else {
		ipassword = strconv.Itoa(int(iClientid)) + clntenq.ClientMobile
	}

	tempHTML := "temp.html"
	if err := os.WriteFile(tempHTML, []byte(r.body), 0644); err != nil {
		return false, fmt.Errorf("failed to write temp HTML: %w", err)
	}

	wkhtmlDir := os.Getenv("WKHTMLTOPDF_PATH")
	if wkhtmlDir == "" {
		return false, fmt.Errorf("WKHTMLTOPDF_PATH is not set")
	}

	wkhtmlPath := filepath.Join(wkhtmlDir, "wkhtmltopdf.exe")
	wkhtmlPath = filepath.ToSlash(wkhtmlPath)

	tempPDF := "temp.pdf"

	cmd := exec.Command(
		wkhtmlPath,
		"--enable-local-file-access",
		"--header-html", r.HeaderFile,
		"--footer-html", r.FooterFile,
		"--margin-top", "20mm",
		"--margin-bottom", "15mm",
		tempHTML,
		filepath.ToSlash(tempPDF),
	)

	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		return false, fmt.Errorf("wkhtmltopdf failed: %s, %w", stderr.String(), err)
	}

	// Password protect PDF
	protectedFile := "protected.pdf"
	if err := EncryptPDF(tempPDF, protectedFile, ipassword, opassword); err != nil {
		return false, fmt.Errorf("failed to protect PDF: %w", err)
	}

	protectedData, err := os.ReadFile(protectedFile)
	if err != nil {
		return false, fmt.Errorf("failed to read protected PDF: %w", err)
	}
	if _, err := output.Write(protectedData); err != nil {
		return false, fmt.Errorf("failed to write final PDF: %w", err)
	}

	os.Remove(tempHTML)
	os.Remove(tempPDF)
	os.Remove(protectedFile)

	return true, nil
}

func EmailTriggerM(icommunication models.Communication, pdfData []byte, txn *gorm.DB) error {
	var client models.Client
	result := txn.First(&client, "id = ?", icommunication.ClientID)
	if result.Error != nil {
		return fmt.Errorf("failed to read Client")
	}
	if client.ClientEmail == "" {
		return fmt.Errorf("Email is not Found")
	}

	iTemplate := icommunication.TemplateName
	var p0033data paramTypes.P0033Data
	var extradatap0033 paramTypes.Extradata = &p0033data
	err := GetItemD(int(icommunication.CompanyID), "P0033", iTemplate, icommunication.EffectiveDate, &extradatap0033)
	if err != nil {
		return err
	}

	sender := icommunication.CompanyEmail
	receiver := client.ClientEmail
	password := p0033data.SenderPassword
	smtpServer := p0033data.SMTPServer
	smtpPort := p0033data.SMTPPort
	emailBody := p0033data.Body
	iDateTime := time.Now().Format("20060102150405")
	fileName := fmt.Sprintf("%s_%s.pdf", icommunication.TemplateName, iDateTime)

	// Send email asynchronously
	go func() {
		m := gomail.NewMessage()
		m.SetHeader("From", sender)
		m.SetHeader("To", receiver)
		m.SetHeader("Subject", p0033data.Subject)
		m.SetBody("text/plain", emailBody)

		// Attach PDF file
		m.Attach(fileName, gomail.SetCopyFunc(func(w io.Writer) error {
			_, err := w.Write(pdfData)
			return err
		}))

		d := gomail.NewDialer(smtpServer, smtpPort, sender, password)
		d.SSL = true

		sendStart := time.Now()
		if err := d.DialAndSend(m); err != nil {
			log.Printf("Failed to send email: %v", err)
		} else {
			log.Printf("Email sent successfully to %s in %v", receiver, time.Since(sendStart))
		}
	}()

	// Send Agent Email asynchronously if allowed
	if icommunication.AgentEmailAllowed == "Y" {
		var agntenq models.Agency
		result := txn.First(&agntenq, "id = ?", icommunication.AgencyID)
		if result.Error != nil {
			return fmt.Errorf("failed to read Agency")
		}
		var agclient models.Client
		result = txn.First(&agclient, "id = ?", agntenq.ClientID)
		if result.Error != nil {
			return fmt.Errorf("failed to read Client")
		}

		if agclient.ClientEmail != "" {
			go func() {
				agentReceiver := agclient.ClientEmail
				iName := GetName(client.CompanyID, client.ID)
				agentEmailBody := fmt.Sprintf(
					"Hi Sir/Madam,\n\nFollowing Email was sent to your Customer %d %s\n\n"+
						"I am from Futura Instech..\n\nThank you!",
					client.ID, iName,
				)

				m := gomail.NewMessage()
				m.SetHeader("From", sender)
				m.SetHeader("To", agentReceiver)
				m.SetHeader("Subject", "Mail Sent to Your Customer")
				m.SetBody("text/plain", agentEmailBody)

				d := gomail.NewDialer(smtpServer, smtpPort, sender, password)
				d.SSL = true

				sendStart := time.Now()
				if err := d.DialAndSend(m); err != nil {
					log.Printf("Failed to send email to Agent: %v", err)
				} else {
					log.Printf("Email sent successfully to agent %s in %v", agentReceiver, time.Since(sendStart))
				}
			}()
		}
	}

	log.Println("Email sent successfully with attachment via office SMTP")
	return nil
}

func createhtml(gohtmlContent string, jsonContent map[string]interface{}, imgFolder string, outFile string) (err error) {
	// Read the HTML file
	jsonContentData, err := json.Marshal(jsonContent)

	// Parse JSON into a map
	var data map[string]interface{}
	err = json.Unmarshal([]byte(jsonContentData), &data)
	if err != nil {
		return err
	}

	// Parse and execute template
	funcMap := CreateFuncMap()
	tmpl, err := template.New(gohtmlContent).Funcs(funcMap).Parse(gohtmlContent)
	if err != nil {
		return err
	}

	// Execute template into a buffer first
	var buf bytes.Buffer
	err = tmpl.Execute(&buf, data)
	if err != nil {
		return err
	}

	// Check for <!DOCTYPE html> and insert if missing
	rendered := buf.String()
	if !strings.HasPrefix(strings.TrimSpace(rendered), "<!DOCTYPE") {
		rendered = "<!DOCTYPE html>\n" + rendered
	}

	// Write final HTML to output file
	err = os.WriteFile(outFile, []byte(rendered), 0644)
	if err != nil {
		return err
	}

	return nil
}

// func EncryptPDF(inputFile, outputFile, userPassword, ownerPassword string) error {
// 	cmd := exec.Command("pdfcpu", "encrypt",
// 		"-upw", userPassword, // User password
// 		"-opw", ownerPassword, // Owner password
// 		"-mode", "rc4", // Encryption mode (RC4)
// 		"-key", "128", // Key length (128-bit)
// 		"-perm", "all", // Full permissions
// 		inputFile, outputFile, // Input and Output files
// 	)
// 	//pdfcpu encrypt -upw -opw -mode -key -perm

// 	// Capture errors if any
// 	var stderr bytes.Buffer
// 	cmd.Stderr = &stderr

// 	// Run the command
// 	err := cmd.Run()
// 	if err != nil {
// 		return fmt.Errorf("pdfcpu encrypt error: %s", stderr.String())
// 	}

// 	fmt.Println("PDF encrypted successfully:", outputFile)
// 	return nil
// }
func EncryptPDF(inputFile, outputFile, userPassword, ownerPassword string) error {

	cmd := exec.Command(
		"pdfcpu",
		"encrypt",
		"--upw", userPassword,
		"--opw", ownerPassword,
		"--mode", "aes",
		"--key", "128",
		"--perm", "all",
		inputFile,
		outputFile,
	)

	var stderr bytes.Buffer
	cmd.Stderr = &stderr

	if err := cmd.Run(); err != nil {
		return fmt.Errorf("pdfcpu encrypt error: %v, details: %s",
			err, stderr.String())
	}

	fmt.Println("PDF encrypted successfully:", outputFile)

	return nil
}

func basicAuth(username, password string) string {
	auth := username + ":" + password
	return encodeBase64(auth)
}

func encodeBase64(data string) string {
	return base64.StdEncoding.EncodeToString([]byte(data))
}
func SendSMSTwilio(iCompany, iclientID uint, itempName, iEffDate string, message string, txn *gorm.DB) error {
	// Fetch client details
	var client models.Client
	result := txn.First(&client, "id = ?", iclientID)
	if result.Error != nil {
		return fmt.Errorf("failed to read Client: %v", result.Error)
	}

	var p0033data paramTypes.P0033Data
	var extradatap0033 paramTypes.Extradata = &p0033data
	err := GetItemD(int(iCompany), "P0033", itempName, iEffDate, &extradatap0033)
	if err != nil {
		return err
	}

	toNumber := client.ClientMobCode + client.ClientMobile
	accountSID := p0033data.SMSSID
	authToken := p0033data.SMSAuthToken
	fromNumber := p0033data.SMSAuthPhoneNo
	urlStr := "https://api.twilio.com/2010-04-01/Accounts/" + accountSID + "/Messages.json"

	// Prepare message payload
	msgData := url.Values{}
	msgData.Set("To", toNumber)
	msgData.Set("From", fromNumber)
	msgData.Set("Body", message)
	msgDataReader := strings.NewReader(msgData.Encode())

	// Send SMS asynchronously
	go func() {
		startTime := time.Now()
		req := fasthttp.AcquireRequest()
		defer fasthttp.ReleaseRequest(req)

		req.SetRequestURI(urlStr)
		req.Header.SetMethod("POST")
		req.Header.SetContentType("application/x-www-form-urlencoded")
		req.Header.Set("Authorization", "Basic "+basicAuth(accountSID, authToken))
		req.SetBodyStream(msgDataReader, msgDataReader.Len())

		resp := fasthttp.AcquireResponse()
		defer fasthttp.ReleaseResponse(resp)

		client := fasthttp.Client{}
		err := client.Do(req, resp)
		if err != nil {
			log.Printf("Failed to send SMS to %s: %v", toNumber, err)
			return
		}

		if resp.StatusCode() == 201 {
			log.Printf("SMS sent successfully to %s in %v", toNumber, time.Since(startTime))
		} else {
			log.Printf("Failed to send SMS to %s, response: %v", toNumber, resp.StatusCode())
		}
	}()

	log.Println("SMS sending initiated asynchronously")
	return nil
}

func CalLoanOS(iCompany uint, iPolicy uint, iBenID uint, iLoanSeq uint, iEffectiveDate string, iLoantype string, txn *gorm.DB) (oCapAmount float64, oBilledAmt float64, oUnBilledAmt float64, oError error) {
	var polenq models.Policy
	result := txn.Find(&polenq, "company_id = ? and id = ?", iCompany, iPolicy)
	if result.Error != nil {
		return 0, 0, 0, result.Error
	}

	var benenq models.Benefit
	result = txn.Find(&benenq, "company_id = ? and id = ?", iCompany, iBenID)
	if result.Error != nil {
		return 0, 0, 0, result.Error
	}

	var loanenq []models.Loan
	if iLoantype == "" {
		result = txn.Find(&loanenq, "company_id = ? and policy_id = ? and loan_seq_number = ? and loan_status = ?", iCompany, iPolicy, iLoanSeq, "AC")
		if result.Error != nil {
			return 0, 0, 0, result.Error
		}
	} else {
		result = txn.Find(&loanenq, "company_id = ? and policy_id = ? and loan_seq_number = ? and loan_status = ? and loan_type = ?", iCompany, iPolicy, iLoanSeq, "AC", iLoantype)
		if result.Error != nil {
			return 0, 0, 0, result.Error
		}

	}

	var q0006data paramTypes.Q0006Data
	var extradata paramTypes.Extradata = &q0006data
	GetItemD(int(iCompany), "Q0006", benenq.BCoverage, benenq.BStartDate, &extradata)

	var p0072data paramTypes.P0072Data
	var extradata1 paramTypes.Extradata = &p0072data
	GetItemD(int(iCompany), "P0072", q0006data.LoanMethod, iEffectiveDate, &extradata1)

	for i := 0; i < len(loanenq); i++ {
		iIntBilled := 0.0
		iIntUnBilled := 0.0
		var loanbill []models.LoanBill
		if iLoantype == "" {
			result = txn.Find(&loanbill, "company_id = ? and policy_id = ? and loan_id = ? and billing_status = ?", iCompany, iPolicy, loanenq[i].ID, "OP")
			if result.Error != nil {
				return 0, 0, 0, result.Error
			}
		} else {
			result = txn.Find(&loanbill, "company_id = ? and policy_id = ? and loan_id = ? and billing_status = ? and loan_type = ?", iCompany, iPolicy, loanenq[i].ID, "OP", iLoantype)
			if result.Error != nil {
				return 0, 0, 0, result.Error
			}
		}
		for j := 0; j < len(loanbill); j++ {
			iIntBilled += loanbill[j].LoanIntAmount
		}

		oLoanOS := loanenq[i].LastCapAmount
		oLoanInt := loanenq[i].LoanIntRate
		_, _, _, iNoOfDays, _, _, _, _ := NoOfDays(iEffectiveDate, loanenq[i].LastIntBillDate)

		if p0072data.LoanInterestType == "C" {
			iIntUnBilled = CompoundInterestForLoan(oLoanOS, oLoanInt, loanenq[i].NextIntBillDate, loanenq[i].LastIntBillDate, loanenq[i].LastCapDate)
		} else if p0072data.LoanInterestType == "S" {
			iIntUnBilled = SimpleInterest(oLoanOS, oLoanInt, float64(iNoOfDays))
		}

		oCapAmount += iIntBilled + iIntUnBilled + oLoanOS
		oBilledAmt += iIntBilled
		oUnBilledAmt += iIntUnBilled

	}

	return RoundFloat(oCapAmount, 2), RoundFloat(oBilledAmt, 2), RoundFloat(oUnBilledAmt, 2), nil

}

// Converts 0 → A, 1 → B, ..., 25 → Z, 26 → AA, 27 → AB, ...
func ColumnIndexToName(index int) string {
	name := ""
	for index >= 0 {
		name = string(rune(index%26+'A')) + name
		index = index/26 - 1
	}
	return name
}

func CompoundInterestForLoan(iPrincipal float64, iInterest float64, iDate1 string, iDate2 string, iDate3 string) (ointrest float64) {

	iDate := GetBusinessDate(1, 0, 0)
	var iNoOfDays1 int64
	var iNoOfDays2 int64
	if iDate < iDate1 {
		_, _, _, iNoOfDays1, _, _, _, _ = NoOfDays(iDate, iDate3)
		_, _, _, iNoOfDays2, _, _, _, _ = NoOfDays(iDate2, iDate3)
	} else {
		_, _, _, iNoOfDays1, _, _, _, _ = NoOfDays(iDate1, iDate3)
		_, _, _, iNoOfDays2, _, _, _, _ = NoOfDays(iDate2, iDate3)
	}

	// Convert days to years
	oDays1 := float64(iNoOfDays1) / 365
	oDays2 := float64(iNoOfDays2) / 365

	annualRate := 1 + (iInterest / 100)

	// Compound amounts for both periods
	amount1 := iPrincipal * math.Pow(annualRate, oDays1)
	amount2 := iPrincipal * math.Pow(annualRate, oDays2)

	interest1 := amount1 - iPrincipal
	interest2 := amount2 - iPrincipal

	ointrest = interest1 - interest2
	return RoundFloat(ointrest, 2)
}

func CalculateCommision(iCompany uint, ipolicy uint, txn *gorm.DB) float64 {
	var polenq models.Policy
	txn.Find(&polenq, "id=?", ipolicy)

	var benefitenq []models.Benefit
	txn.Find(&benefitenq, "policy_id = ? and b_status =  ?", ipolicy, "IF")

	var commissionamt float64

	//Noofinstalment := GetNoIstalments(polenq.PaidToDate, polenq.BTDate, polenq.PFreq)

	Totalinstfromrcd := GetNoIstalments(polenq.PRCD, polenq.PaidToDate, polenq.PFreq)

	nomonths, _ := ConvertInstallmentsToMonths(Totalinstfromrcd, polenq.PFreq)

	for i := 0; i < len(benefitenq); i++ {

		commrate := GetCommissionRates(iCompany, benefitenq[i].BCoverage, uint(nomonths), polenq.PaidToDate)
		commission := benefitenq[i].BPrem * commrate

		commissionamt += commission
	}

	return commissionamt
}

func ConvertInstallmentsToMonths(installments int, frequency string) (int, int) {
	var monthsPerInstallment int

	switch frequency {
	case "M":
		monthsPerInstallment = 1

	case "Q":
		monthsPerInstallment = 3
	case "H":
		monthsPerInstallment = 6
	case "Y":
		monthsPerInstallment = 12

	}

	return installments * monthsPerInstallment, monthsPerInstallment
}

// calculate commission for lapse policy

func CalculateCommisionLA(iCompany uint, ipolicy uint, txn *gorm.DB) float64 {
	var polenq models.Policy
	txn.Find(&polenq, "id = ?", ipolicy)

	var benefitenq []models.Benefit
	txn.Find(&benefitenq, "policy_id = ? AND b_status = ?", ipolicy, "LA")

	// Get number of months between PRCD and PaidToDate
	currentDate := Date2String(time.Now())
	totalInstFromRCD := GetNoIstalmentsLA(polenq.PaidToDate, currentDate, polenq.PFreq)
	var commissionamt float64

	for j := 0; j < totalInstFromRCD; j++ {

		nomonths1, freqinno := ConvertInstallmentsToMonths(totalInstFromRCD, polenq.PFreq)
		noofmonths := nomonths1 + freqinno*j
		for i := 0; i < len(benefitenq); i++ {

			if polenq.PaidToDate <= benefitenq[i].BPremCessDate {
				commrate := GetCommissionRates(iCompany, benefitenq[i].BCoverage, uint(noofmonths), polenq.PaidToDate)
				commission := benefitenq[i].BPrem * commrate
				commissionamt += commission
			} else {

				return 0
			}
		}
	}
	return commissionamt
}

func GetNoIstalmentsLA(iFromDate, iToDate, iFrequency string) (oInstalments int) {

	fromDate := String2Date(iFromDate)
	toDate := String2Date(iToDate)
	method := "M"
	var noinstalments float64

	year1, month1, _, _, _, _ := DateDiff(fromDate, toDate, method)
	fmt.Println("Shubham", iFromDate, iToDate, iFrequency, year1, month1)
	var dd1 string
	var dd2 string
	dd1 = iFromDate[6:8] // DD paid to date
	dd2 = iToDate[6:8]   //DD current date
	switch {

	case iFrequency == "Y":
		// 10 and 0  10
		noinstalments = (float64(year1) / 1)
		noinst1 := float32((year1 * 1) + (month1))
		noinst2 := int(noinst1)
		if noinst1 == float32(noinst2) {

			if dd2 <= dd1 {
				noinstalments = noinstalments - 1
			}
		}
		noinstalments = noinstalments + 1
		oInstalments = int(noinstalments)
		return oInstalments
	case iFrequency == "H":
		// 10 and 6  10*2 + 6/6 =  21
		noinstalments := float32((year1 * 2) + (month1 / 6))
		noinst1 := float32((year1 * 2) + (month1))
		noinst2 := int(noinst1)
		if noinst1 == float32(noinst2) {

			if dd2 <= dd1 {
				noinstalments = noinstalments - 1
			}
		}
		noinstalments = noinstalments + 1
		oInstalments = int(noinstalments)
		return oInstalments

	case iFrequency == "Q":
		// 5 9   = 5 * 4  + 9/3    20 + 3
		noinstalments := float32((year1 * 4) + (month1 / 3))
		noinst1 := float32((year1 * 4) + (month1))

		noinst2 := int(noinst1)
		if noinst1 == float32(noinst2) {

			if dd2 <= dd1 {
				noinstalments = noinstalments - 1
			}
		}
		noinstalments = noinstalments + 1
		oInstalments = int(noinstalments)
		return oInstalments
	case iFrequency == "M":
		noinstalments := float32((year1 * 12) + (month1))
		noinst1 := float32((year1 * 12) + (month1))
		noinst2 := int(noinst1)
		if noinst1 == float32(noinst2) {

			if dd2 <= dd1 {
				noinstalments = noinstalments - 1
			}
		}
		noinstalments = noinstalments + 1
		oInstalments = int(noinstalments)
		return oInstalments
	case iFrequency == "S":
		oInstalments := 1
		return oInstalments

	}
	return
}

func TDFCOLAD(iCompany uint, iPolicy uint, iFunction string, iTranno uint, iRevFlag string, txn *gorm.DB) (string, error) {
	var policy models.Policy
	var tdfpolicy models.TDFPolicy
	var tdfrule models.TDFRule

	var q0005data paramTypes.Q0005Data
	var extradataq0005 paramTypes.Extradata = &q0005data

	result := txn.First(&tdfrule, "company_id = ? and tdf_type = ?", iCompany, iFunction)
	if result.Error != nil {
		txn.Rollback()
		return "", result.Error
	}
	result = txn.First(&policy, "company_id = ? and id = ?", iCompany, iPolicy)
	if result.Error != nil {
		return "", result.Error
	}

	err := GetItemD(int(iCompany), "Q0005", policy.PProduct, policy.PRCD, &extradataq0005)
	if err != nil {
		txn.Rollback()
		return "", err
	}

	iNewDate := AddLeadDays(policy.AnnivDate, (-1 * q0005data.BillingLeadDays))

	results := txn.First(&tdfpolicy, "company_id = ? and policy_id = ? and tdf_type = ?", iCompany, iPolicy, iFunction)
	if result.Error != nil {
		txn.Rollback()
		return "", result.Error
	}
	if results.Error != nil {
		tdfpolicy.CompanyID = iCompany
		tdfpolicy.PolicyID = iPolicy
		tdfpolicy.Seqno = tdfrule.Seqno
		tdfpolicy.TDFType = iFunction
		tdfpolicy.EffectiveDate = iNewDate
		tdfpolicy.Tranno = iTranno
		result = txn.Create(&tdfpolicy)
		if result.Error != nil {
			txn.Rollback()
			return "", result.Error
		}

		return "", nil
	} else {
		result = txn.Delete(&tdfpolicy)
		if result.Error != nil {
			txn.Rollback()
			return "", result.Error
		}

		iNxtAnnDate := GetNextYr(policy.AnnivDate)
		oAnnivDate := AddLeadDays(iNxtAnnDate, (-1 * q0005data.BillingLeadDays))
		var tdfpolicy models.TDFPolicy
		tdfpolicy.CompanyID = iCompany
		tdfpolicy.PolicyID = iPolicy
		tdfpolicy.Seqno = tdfrule.Seqno
		tdfpolicy.TDFType = iFunction
		tdfpolicy.ID = 0
		tdfpolicy.EffectiveDate = oAnnivDate
		tdfpolicy.Tranno = iTranno

		result = txn.Create(&tdfpolicy)
		if result.Error != nil {
			txn.Rollback()
			return "", result.Error
		}

		return "", nil
	}
}

func RoundUpToNext1000(n float64) float64 {
	return math.Ceil(n/1000.0) * 1000
}

func RoundToNearest100(val float64) float64 {
	return math.Round(val/100.0) * 100.0
}

func DiscountCalculationForCola(iCompany uint, iNewSA float64, iNewAnnPrem float64, iDiscType string, iDiscMethod string, iDate string, prevAnnPrem *int, prevBandIndex *int) (float64, error) {

	var oValue float64

	switch iDiscType {
	case "S":
		// Fetch Sum Assured bands
		var q0017data paramTypes.Q0017Data
		var extradata paramTypes.Extradata = &q0017data
		if err := GetItemD(int(iCompany), "Q0017", iDiscMethod, iDate, &extradata); err != nil {
			return 0.0, err
		}

		currentSA := int(iNewSA)
		currentPrem := int(iNewAnnPrem)
		var oDiscount uint
		currentBandIndex := -1

		// Find applicable SA band
		for i := len(q0017data.SaBand) - 1; i >= 0; i-- {
			if currentSA >= int(q0017data.SaBand[i].Sa) {
				currentBandIndex = i
				break
			}
		}

		if currentBandIndex != -1 {
			if *prevBandIndex != currentBandIndex {
				// First time in this band → full discount
				oDiscount = uint(q0017data.SaBand[currentBandIndex].Discount) * uint(currentPrem) / 100
			} else {
				// Same band → incremental discount
				diff := currentPrem - *prevAnnPrem
				if diff > 0 {
					oDiscount = uint(q0017data.SaBand[currentBandIndex].Discount) * uint(diff) / 100
				}
			}
			*prevAnnPrem = currentPrem
			*prevBandIndex = currentBandIndex
		}

		return float64(oDiscount), nil

	case "P":
		// Fetch Premium bands
		var q0018data paramTypes.Q0018Data
		var extradata paramTypes.Extradata = &q0018data
		if err := GetItemD(int(iCompany), "Q0018", iDiscMethod, iDate, &extradata); err != nil {
			return 0.0, err
		}

		currentPrem := int(iNewAnnPrem)
		var oDiscount uint
		currentBandIndex := -1

		// Find applicable Premium band
		for i := len(q0018data.PremBand) - 1; i >= 0; i-- {
			if currentPrem >= int(q0018data.PremBand[i].AnnPrem) {
				currentBandIndex = i
				break
			}
		}

		if currentBandIndex != -1 {
			if *prevBandIndex != currentBandIndex {
				oDiscount = uint(q0018data.PremBand[currentBandIndex].Discount) * uint(currentPrem) / 100
			} else {
				diff := currentPrem - *prevAnnPrem
				if diff > 0 {
					oDiscount = uint(q0018data.PremBand[currentBandIndex].Discount) * uint(diff) / 100
				}
			}
			*prevAnnPrem = currentPrem
			*prevBandIndex = currentBandIndex
		}

		return float64(oDiscount), nil
	}

	return oValue, nil
}

func CalculateFutureCommission(iCompany uint, ipolicy uint, ifuturedate string, txn *gorm.DB) float64 {
	var polenq models.Policy
	txn.Find(&polenq, "id = ?", ipolicy)

	var benefitenq []models.Benefit
	txn.Find(&benefitenq, "policy_id = ? AND b_status = ?", ipolicy, "IF")

	// Get number of months between PRCD and PaidToDate
	totalInstFromPTD := GetNoIstalmentsLA(polenq.PaidToDate, ifuturedate, polenq.PFreq)
	var commissionamt float64

	for j := 0; j < totalInstFromPTD; j++ {

		nomonths1, freqinno := ConvertInstallmentsToMonths(totalInstFromPTD, polenq.PFreq)
		noofmonths := nomonths1 + freqinno*j
		for i := 0; i < len(benefitenq); i++ {

			if polenq.PaidToDate <= benefitenq[i].BPremCessDate {
				commrate := GetCommissionRates(iCompany, benefitenq[i].BCoverage, uint(noofmonths), polenq.PaidToDate)
				commission := benefitenq[i].BPrem * commrate
				commissionamt += commission
			} else {

				return 0
			}
		}
	}
	return commissionamt
}

func ColaSurrenderCalc(iCompany uint, iPolicy uint, iCoverage string) (oTotalPrem float64, oTotalPaidPrem float64) {

	var colaenq []models.Cola
	result := initializers.DB.Find(&colaenq, "company_id = ? and policy_id = ?", iCompany, iPolicy)
	if result.Error != nil {
		return 0.0, 0.0
	}

	oTotalPrem = 0.0
	for i := 0; i < len(colaenq); i++ {
		oTotalPrem += colaenq[i].BTotalAnnualPrem
	}

	iAccount := "PremiumAccount" + iCoverage
	var glmoves []models.GlMove
	result = initializers.DB.Find(&glmoves, "company_id = ? and gl_rdocno = ? and account_code = ?", iCompany, iPolicy, iAccount)
	if result.Error != nil {
		return 0.0, 0.0
	}

	oTotalPaidPrem = 0.0
	for j := 0; j < len(glmoves); j++ {
		oTotalPaidPrem += glmoves[j].ContractAmount
	}

	return RoundFloat(oTotalPrem, 2), RoundFloat(oTotalPaidPrem, 2)

}

// Created ValidteClientWorkN - txn implementation Ommission
// 2025-10-21 txn implemented by Lakshmi
func ValidateClientWorkN(clientwork models.ClientWork, userco uint, userlan uint, iDate string, iKey string, txn *gorm.DB) (string error) {

	var p0065data paramTypes.P0065Data
	var extradatap0065 paramTypes.Extradata = &p0065data

	err := GetItemD(int(userco), "P0065", iKey, "0", &extradatap0065)
	if err != nil {
		return errors.New(err.Error())
	}

	for i := 0; i < len(p0065data.FieldList); i++ {

		var fv interface{}
		r := reflect.ValueOf(clientwork)
		f := reflect.Indirect(r).FieldByName(p0065data.FieldList[i].Field)
		if f.IsValid() {
			fv = f.Interface()
		} else {
			continue
		}

		if isFieldZero(fv) {
			shortCode := p0065data.FieldList[i].ErrorCode
			longDesc, _ := GetErrorDesc(userco, userlan, shortCode)
			return errors.New(shortCode + " : " + longDesc)
		}

	}

	var client models.Client
	clientid := clientwork.ClientID
	initializers.DB.Find(&client, "company_id = ? and id = ?", userco, clientid)

	if client.ClientStatus != "AC" {
		shortCode := "GL221" // InValid Status
		longDesc, _ := GetErrorDesc(userco, userlan, shortCode)
		return errors.New(shortCode + ":" + longDesc)
	}
	var employer models.Client
	employerid := clientwork.EmployerID
	initializers.DB.Find(&employer, "company_id = ? and id = ?", userco, employerid)

	if employer.ClientStatus != "AC" {
		shortCode := "GL221" // InValid Status
		longDesc, _ := GetErrorDesc(userco, userlan, shortCode)
		return errors.New(shortCode + ":" + longDesc)
	}

	if clientwork.StartDate > iDate {
		shortCode := "GL656"
		longDesc, _ := GetErrorDesc(userco, userlan, shortCode)
		return errors.New(shortCode + ":" + longDesc)
	}

	if clientwork.EndDate < iDate {
		shortCode := "GL657"
		longDesc, _ := GetErrorDesc(userco, userlan, shortCode)
		return errors.New(shortCode + ":" + longDesc)
	}
	return nil
}

func GetSearchableFields(model interface{}) []string {
	t := reflect.TypeOf(model)
	if t.Kind() == reflect.Ptr {
		t = t.Elem()
	}

	var fields []string
	for i := 0; i < t.NumField(); i++ {
		f := t.Field(i)

		// ✅ Handle embedded structs recursively
		if f.Anonymous {
			embeddedFields := GetSearchableFields(reflect.New(f.Type).Interface())
			fields = append(fields, embeddedFields...)
			continue
		}

		gormTag := f.Tag.Get("gorm")
		if gormTag != "" && !strings.Contains(gormTag, "-") {
			colName := f.Tag.Get("column")
			if colName == "" {
				colName = ToSnakeCase(f.Name)
			}
			fields = append(fields, colName)
		}
	}

	return fields
}

// simple snake_case converter
func ToSnakeCase(str string) string {
	if str == "" {
		return ""
	}
	if str == strings.ToUpper(str) {
		return strings.ToLower(str)
	}

	var result []rune
	for i, r := range str {
		if unicode.IsUpper(r) {
			if i > 0 && (unicode.IsLower(rune(str[i-1])) || (i+1 < len(str) && unicode.IsLower(rune(str[i+1])))) {
				result = append(result, '_')
			}
			result = append(result, unicode.ToLower(r))
		} else {
			result = append(result, r)
		}
	}
	return string(result)
}

/*
=====================================================================
PROCESS TABLE DATA FORMATTING OF GOHTML TEMPLATE BEGINS HERE
=====================================================================

ProcessTable performs all table-related processing.
Parameters:
	htmlContent
	    Pointer to the existing HTML document.
	fieldName
	    Name of the field used in the GoHTML.
	    Example:
	    "otable_data"
	tableValue
	    Actual value of the table field.
	    Supported values:
	    - map[string]interface{}
	    - JSON string
	    - []byte containing JSON
	    - other JSON-compatible values
	format
	    Table formatting instruction.
	    Examples:
	    "t4"
	    "T4"
	    "t10"
	    t4 means:
	        t = table
	        4 = maximum 4 data columns
The function:
	1. Validates the table format.
	2. Generates the exact GoHTML placeholder.
	3. Generates the table HTML.
	4. Replaces the placeholder.
	5. Generates table CSS.
	6. Injects CSS into the existing <style> tag.
The supplied htmlContent is modified in-place.
===========================================================
*/

func ProcessTable(htmlContent *string, fieldName string, tableValue interface{}, format string, orientation string, originalExpression string) error {

	if htmlContent == nil {
		return fmt.Errorf("htmlContent cannot be nil")
	}

	/*
		=======================================================
		1. DETERMINE TABLE SIZE
		=======================================================
	*/

	columnCount, isTable := parseTableFormat(format)

	if !isTable {
		return fmt.Errorf("invalid table format %q: expected tN or TN", format)
	}

	/*
		=======================================================
		2. BUILD EXACT GOHTML PLACEHOLDER
		=======================================================

		For:

		    fieldName = otable_data
		    format    = t4

		we generate:

		    {{ formatNumber $.otable_data "t4" }}
	*/

	// placeholder := buildPlaceholder(fieldName, format, orientation)
	placeholder := originalExpression

	/*
		=======================================================
		3. CONVERT TABLE DATA
		=======================================================
	*/

	data, err := toJSONValue(tableValue) // for all type of fields

	if err != nil {
		return fmt.Errorf("unable to convert table data: %w", err)
	}

	/*
		=======================================================
		4. GENERATE TABLE HTML (all field types supported)
		=======================================================
	*/
	tableHTML := buildTableHTMLForValue(data, fieldName, columnCount, orientation)

	/*
		=======================================================
		5. REPLACE PLACEHOLDER
		=======================================================
	*/

	if !strings.Contains(
		*htmlContent,
		placeholder,
	) {

		return fmt.Errorf("table placeholder not found: %s", placeholder)
	}

	*htmlContent = strings.Replace(*htmlContent, placeholder, tableHTML, 1)

	/*
		=======================================================
		6. GENERATE TABLE CSS
		=======================================================
	*/

	tableCSS := buildTableCSS()

	/*
		=======================================================
		7. INJECT CSS INTO <style>
		=======================================================

		Because ProcessTable can be called multiple times,
		injectCSS() checks whether the table CSS is already
		present.

		Therefore:

		    First table -> CSS inserted

		    Second table -> CSS not duplicated

		    Third table -> CSS not duplicated
	*/

	updatedHTML, err := injectCSS(*htmlContent, tableCSS)

	if err != nil {
		return err
	}

	*htmlContent = updatedHTML

	return nil
}

/*
===========================================================
PARSE TABLE FORMAT
===========================================================

Examples:

	t4   -> table, 4 columns
	T4   -> table, 4 columns
	t10  -> table, 10 columns
	t15  -> table, maximum 10 columns

Invalid:

	x4
	x10
	t
	t0
	abc

Maximum allowed = 10.
===========================================================
*/

func parseTableFormat(format string) (int, bool) {

	format =
		strings.TrimSpace(format)

	if len(format) < 2 {
		return 0, false
	}

	/*
		-------------------------------------------------------
		First character must be t or T.
		-------------------------------------------------------
	*/

	if format[0] != 't' &&
		format[0] != 'T' {

		return 0, false
	}

	/*
		-------------------------------------------------------
		Remaining characters must be numeric.
		-------------------------------------------------------
	*/

	count, err :=
		strconv.Atoi(format[1:])

	if err != nil {
		return 0, false
	}

	if count <= 0 {
		return 0, false
	}

	/*
		-------------------------------------------------------
		Maximum table size = 10.
		-------------------------------------------------------
	*/

	// if count > 10 {
	// 	count = 10
	// }

	return count, true
}

/*
===========================================================
GET TABLE TITLE
===========================================================

Reads:

	"TableGridTitle": "Insurers/Features"

The title is used as the first table header.

If the field is absent, "" is used.
===========================================================
*/

func getTableTitle(data map[string]interface{}) string {
	// TFH4 is the preferred inner grid title. Keep the older
	// TableGridTitle key working for backward compatibility.
	const defaultGridTitle = ""
	if gridtitle := getMetadataString(data, "TFH4"); gridtitle != "" {
		return gridtitle
	}
	if gridtitle := getMetadataString(data, "TableGridTitle"); gridtitle != "" {
		return gridtitle
	}
	return defaultGridTitle
}

func getOuterHeading(data map[string]interface{}) string {
	return getMetadataString(data, "TFH1")
}

func getOuterSubHeading(data map[string]interface{}) string {
	return getMetadataString(data, "TFH2")
}

func getInnerTableHeading(data map[string]interface{}) string {
	// Support the previous key too, so older JSON still renders.
	if heading := getMetadataString(data, "TFH3"); heading != "" {
		return heading
	}
	return getMetadataString(data, "TableHeading")
}

func getInnerFooterHeading(data map[string]interface{}) string {
	if heading := getMetadataString(data, "TFH5"); heading != "" {
		return heading
	}
	return getMetadataString(data, "FooterHeading")
}

func getOuterFooter(data map[string]interface{}) string {
	return getMetadataString(data, "TFH6")
}

func getMetadataString(data map[string]interface{}, key string) string {
	value, exists := data[key]
	if !exists || value == nil {
		return ""
	}
	text, ok := value.(string)
	if !ok {
		return ""
	}
	return strings.TrimSpace(text)
}

func isTableMetadata(key string) bool {
	switch key {
	case "TFH1", "TFH2", "TFH3", "TFH4", "TFH5", "TFH6",
		"Heading", "SubHeading", "TableHeading", "TableGridTitle", "FooterHeading", "FootNotes":
		return true
	default:
		return false
	}
}

/*
===========================================================
GENERIC JSON TABLE SUPPORT
===========================================================

Supported values:

	scalar       -> label/value table
	[]any        -> vertical or horizontal 1-D table
	[][]any      -> matrix; *_hor transposes the matrix
	map[string]any -> key/value table, vertical or horizontal
	map-of-maps  -> existing comparison-table format

The orientation is inferred from the field name suffix _ver or _hor.
If neither suffix is present, vertical is used.
*/
func toJSONValue(value interface{}) (interface{}, error) {
	switch v := value.(type) {
	case string:
		var decoded interface{}
		if err := json.Unmarshal([]byte(v), &decoded); err == nil {
			return decoded, nil
		}
		return v, nil
	case []byte:
		var decoded interface{}
		if err := json.Unmarshal(v, &decoded); err != nil {
			return nil, err
		}
		return decoded, nil
	default:
		raw, err := json.Marshal(value)
		if err != nil {
			return nil, err
		}
		var decoded interface{}
		if err := json.Unmarshal(raw, &decoded); err != nil {
			return nil, err
		}
		return decoded, nil
	}
}

func buildTableHTMLForValue(value interface{}, fieldName string, maxColumns int, orientation string) string {
	// Keep the established comparison-table renderer for map-of-map data.
	if obj, ok := value.(map[string]interface{}); ok {
		// Optional metadata wrapper: {"TFH1": "...", "data": ...}.
		if payload, exists := obj["data"]; exists {
			meta := map[string]interface{}{}
			for k, v := range obj {
				if k != "data" {
					meta[k] = v
				}
			}
			return buildSimpleTableHTML(payload, maxColumns, orientation, meta)
		}
		for key, item := range obj {
			if isTableMetadata(key) {
				continue
			}
			if _, isObject := item.(map[string]interface{}); isObject {
				return buildTableHTML(obj, maxColumns)
			}
		}
	}
	return buildSimpleTableHTML(value, maxColumns, orientation, nil)
}

func buildSimpleTableHTML(value interface{}, maxColumns int, orientation string, metadata map[string]interface{}) string {
	if orientation == "" {
		orientation = "v" // backward-compatible default when third argument is omitted
	}

	var b strings.Builder
	if metadata != nil {
		if h := getOuterHeading(metadata); h != "" {
			b.WriteString(`<div class="tabledata-outer-heading">` + escapeHTML(h) + `</div>` + "\n")
		}
		if h := getOuterSubHeading(metadata); h != "" {
			b.WriteString(`<div class="tabledata-outer-subheading">` + escapeHTML(h) + `</div>` + "\n")
		}
	}
	b.WriteString(`<table class="tabledata-table">` + "\n")

	switch v := value.(type) {
	case []interface{}:
		if isMapArray(v) {
			// 2D map array: map keys are column titles; each map is a data row.
			columnSet := make(map[string]bool)
			for _, item := range v {
				rowMap, _ := item.(map[string]interface{})
				for key := range rowMap {
					columnSet[key] = true
				}
			}
			columns := make([]string, 0, len(columnSet))
			for key := range columnSet {
				columns = append(columns, key)
			}
			sort.Strings(columns)
			if len(columns) > maxColumns {
				columns = columns[:maxColumns]
			}
			b.WriteString("<thead><tr>")
			for _, key := range columns {
				b.WriteString(`<th class="tabledata-column">` + escapeHTML(key) + `</th>`)
			}
			b.WriteString("</tr></thead><tbody>\n")
			for _, item := range v {
				rowMap, _ := item.(map[string]interface{})
				b.WriteString("<tr>")
				for _, key := range columns {
					b.WriteString(`<td class="tabledata-value">` + escapeHTML(valueToString(rowMap[key])) + `</td>`)
				}
				b.WriteString("</tr>\n")
			}
			b.WriteString("</tbody>\n")
		} else if is2DArray(v) {
			rows := make([][]interface{}, 0, len(v))
			for _, item := range v {
				row, _ := item.([]interface{})
				rows = append(rows, row)
			}
			if orientation == "h" {
				rows = transposeRows(rows)
			}
			b.WriteString("<tbody>\n")
			for _, row := range rows {
				b.WriteString("<tr>")
				limit := len(row)
				if limit > maxColumns {
					limit = maxColumns
				}
				for i := 0; i < limit; i++ {
					b.WriteString(`<td class="tabledata-value">` + escapeHTML(valueToString(row[i])) + `</td>`)
				}
				b.WriteString("</tr>\n")
			}
			b.WriteString("</tbody>\n")
		} else if orientation == "h" {
			// 1D array: values only, no synthetic column headings.
			b.WriteString("<tbody><tr>")
			limit := len(v)
			if limit > maxColumns {
				limit = maxColumns
			}
			for i := 0; i < limit; i++ {
				b.WriteString(`<td class="tabledata-value">` + escapeHTML(valueToString(v[i])) + `</td>`)
			}
			b.WriteString("</tr></tbody>\n")
		} else {
			// 1D array: values only, one value per row.
			limit := len(v)
			if limit > 100 {
				limit = 100
			}
			b.WriteString("<tbody>\n")
			for _, item := range v[:limit] {
				b.WriteString(`<tr><td class="tabledata-value">` + escapeHTML(valueToString(item)) + `</td></tr>` + "\n")
			}
			b.WriteString("</tbody>\n")
		}
	case map[string]interface{}:
		keys := make([]string, 0, len(v))
		for k := range v {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		if orientation == "h" {
			if len(keys) > maxColumns {
				keys = keys[:maxColumns]
			}
			// Map keys are meaningful titles, so keep them as headers.
			b.WriteString("<thead><tr>")
			for _, k := range keys {
				b.WriteString(`<th class="tabledata-column">` + escapeHTML(k) + `</th>`)
			}
			b.WriteString("</tr></thead><tbody><tr>")
			for _, k := range keys {
				b.WriteString(`<td class="tabledata-value">` + escapeHTML(valueToString(v[k])) + `</td>`)
			}
			b.WriteString("</tr></tbody>\n")
		} else {
			// A 1D map is a key/value table;
			limit := len(keys)
			if limit > 100 {
				limit = 100
			}
			for _, k := range keys[:limit] {
				b.WriteString(`<tr><td class="tabledata-row-heading">` + escapeHTML(k) + `</td><td class="tabledata-value">` + escapeHTML(valueToString(v[k])) + `</td></tr>` + "\n")
			}
			b.WriteString("</tbody>\n")
		}
	default:
		// Scalar: exactly one cell containing the value, with no label/header.
		b.WriteString(`<tbody><tr><td class="tabledata-value">` + escapeHTML(valueToString(v)) + `</td></tr></tbody>` + "\n")
	}
	b.WriteString("</table>\n")
	if metadata != nil {
		if h := getInnerFooterHeading(metadata); h != "" {
			b.WriteString(`<div class="tabledata-outer-subheading">` + escapeHTML(h) + `</div>` + "\n")
		}
		if h := getOuterFooter(metadata); h != "" {
			b.WriteString(`<div class="tabledata-outer-footer">` + escapeHTML(h) + `</div>` + "\n")
		}
	}
	return b.String()
}

func isMapArray(v []interface{}) bool {
	if len(v) == 0 {
		return false
	}
	_, ok := v[0].(map[string]interface{})
	return ok
}

func is2DArray(v []interface{}) bool {
	if len(v) == 0 {
		return false
	}
	_, ok := v[0].([]interface{})
	return ok
}

func transposeRows(rows [][]interface{}) [][]interface{} {
	max := 0
	for _, row := range rows {
		if len(row) > max {
			max = len(row)
		}
	}
	out := make([][]interface{}, max)
	for c := 0; c < max; c++ {
		out[c] = make([]interface{}, 0, len(rows))
		for _, row := range rows {
			if c < len(row) {
				out[c] = append(out[c], row[c])
			} else {
				out[c] = append(out[c], nil)
			}
		}
	}
	return out
}

/*
===========================================================
GET TABLE COLUMNS
===========================================================

TableGridTitle is metadata and is NOT considered a row.

Column names are collected from the inner objects.
===========================================================
*/

func getColumns(data map[string]interface{}, maxColumns int) []string {

	columnSet :=
		make(map[string]bool)

	for rowName, rowValue := range data {
		/*
			---------------------------------------------------
			TableGridTitle is not a table row.
			---------------------------------------------------
		*/

		if isTableMetadata(rowName) {
			continue
		}

		row, ok :=
			rowValue.(map[string]interface{})

		if !ok {
			continue
		}

		for columnName := range row {
			columnSet[columnName] = true
		}
	}

	columns := make([]string, 0, len(columnSet))

	for columnName := range columnSet {
		columns = append(columns, columnName)
	}

	/*
		-------------------------------------------------------
		Sort for deterministic output.
		-------------------------------------------------------
	*/

	sort.Strings(columns)

	/*
		-------------------------------------------------------
		Apply tN maximum.
		-------------------------------------------------------
	*/

	if len(columns) > maxColumns {
		columns = columns[:maxColumns]
	}

	return columns
}

/*
===========================================================
BUILD TABLE HTML
===========================================================
*/

func buildTableHTML(data map[string]interface{}, maxColumns int) string {
	outerHeading := getOuterHeading(data)             // TFH1: centered above table
	outerSubHeading := getOuterSubHeading(data)       // TFH2: left aligned above table
	innerHeading := getInnerTableHeading(data)        // TFH3: centered row inside table
	tableTitle := getTableTitle(data)                 // TFH4: normal grid header cell
	innerFooterHeading := getInnerFooterHeading(data) // TFH5: final row inside table
	outerFooter := getOuterFooter(data)               // TFH6: left aligned below table

	columns := getColumns(data, maxColumns)
	colspan := strconv.Itoa(len(columns) + 1) // row-label column plus product columns

	var b strings.Builder

	// Outer headings are deliberately outside the <table> element.
	if outerHeading != "" {
		b.WriteString(`<div class="tabledata-outer-heading">`)
		b.WriteString(escapeHTML(outerHeading))
		b.WriteString("</div>\n")
	}
	if outerSubHeading != "" {
		b.WriteString(`<div class="tabledata-outer-subheading">`)
		b.WriteString(escapeHTML(outerSubHeading))
		b.WriteString("</div>\n")
	}

	b.WriteString(`<table class="tabledata-table">` + "\n<thead>\n")

	// TFH3: optional inner heading spanning every table column.
	if innerHeading != "" {
		b.WriteString(`<tr class="tabledata-table-heading"><th colspan="` + colspan + `">`)
		b.WriteString(escapeHTML(innerHeading))
		b.WriteString("</th></tr>\n")
	}

	// TFH4 (or legacy TableGridTitle): first cell in the regular grid header.
	b.WriteString(`<tr><th class="tabledata-heading">`)
	b.WriteString(escapeHTML(tableTitle))
	b.WriteString("</th>\n")
	for _, column := range columns {
		b.WriteString(`<th class="tabledata-column">`)
		b.WriteString(escapeHTML(column))
		b.WriteString("</th>\n")
	}
	b.WriteString("</tr>\n</thead>\n<tbody>\n")

	rowNames := make([]string, 0, len(data))
	for rowName := range data {
		if isTableMetadata(rowName) {
			continue
		}
		if _, ok := data[rowName].(map[string]interface{}); ok {
			rowNames = append(rowNames, rowName)
		}
	}
	sort.Strings(rowNames)

	for _, rowName := range rowNames {
		row := data[rowName].(map[string]interface{})
		b.WriteString(`<tr><td class="tabledata-row-heading">`)
		b.WriteString(escapeHTML(rowName))
		b.WriteString("</td>\n")
		for _, column := range columns {
			value := interface{}(nil)
			if cellValue, exists := row[column]; exists {
				value = cellValue
			}
			b.WriteString(`<td class="tabledata-value">`)
			b.WriteString(escapeHTML(valueToString(value)))
			b.WriteString("</td>\n")
		}
		b.WriteString("</tr>\n")
	}
	b.WriteString("</tbody>\n")

	// TFH5: optional footer row inside the table, left aligned.
	if innerFooterHeading != "" {
		b.WriteString(`<tfoot><tr class="tabledata-footer-heading"><td colspan="` + colspan + `">`)
		b.WriteString(escapeHTML(innerFooterHeading))
		b.WriteString("</td></tr></tfoot>\n")
	}
	b.WriteString("</table>\n")

	// TFH6: optional reference/note outside and below the table.
	if outerFooter != "" {
		b.WriteString(`<div class="tabledata-outer-footer">`)
		b.WriteString(escapeHTML(outerFooter))
		b.WriteString("</div>\n")
	}
	return b.String()
}

/*
===========================================================
CONVERT CELL VALUE TO STRING
===========================================================
*/

func valueToString(value interface{}) string {

	if value == nil {
		return "-"
	}

	switch v := value.(type) {
	case string:
		if strings.TrimSpace(v) == "" {
			return "-"
		}
		return v

	case float64:
		if v == float64(int64(v)) {
			return strconv.FormatInt(int64(v), 10)
		}

		return strconv.FormatFloat(v, 'f', -1, 64)

	case float32:
		return strconv.FormatFloat(float64(v), 'f', -1, 32)

	case bool:
		return strconv.FormatBool(v)

	default:
		return fmt.Sprintf("%v", value)
	}
}

/*
===========================================================
BUILD TABLE CSS
===========================================================
*/

func buildTableCSS() string {

	return `
/*
===========================================================
GENERATED TABLE DATA CSS
===========================================================
*/

.tabledata-outer-heading {
    width: 100%;
    text-align: center;
    font-weight: bold;
    margin: 0 0 6px 0;
}

.tabledata-outer-subheading {
    width: 100%;
    text-align: left;
    margin: 0 0 8px 0;
}

.tabledata-outer-footer {
    width: 100%;
    text-align: left;
    font-size: 12px;
    margin: 6px 0 0 0;
}

.tabledata-table {
    width: 100%;
    border-collapse: collapse;
    table-layout: fixed;
    font-family: Arial, sans-serif;
    font-size: 14px;
    margin-top: 15px;
    margin-bottom: 15px;
}

.tabledata-table th,
.tabledata-table td {
    border: 1px solid #999;
    padding: 8px;
    text-align: left;
    vertical-align: top;
    word-wrap: break-word;
    overflow-wrap: break-word;
}

.tabledata-table thead th {
    font-weight: bold;
    background-color: #f2f2f2;
}

.tabledata-heading {
    width: 20%;
}

.tabledata-column {
    text-align: center;
}

/*
===========================================================
OPTIONAL TABLE HEADING
===========================================================
*/

.tabledata-table-heading th {
    text-align: center;
    font-weight: bold;
    background-color: #f2f2f2;
}

/*
===========================================================
OPTIONAL FOOTER HEADING
===========================================================
*/

.tabledata-footer-heading td {
    text-align: left;
    font-weight: bold;
    background-color: #ffffff;
}

.tabledata-row-heading {
    font-weight: bold;
    background-color: #f7f7f7;
}

.tabledata-value {
    background-color: #ffffff;
}
`
}

/*
===========================================================
INJECT CSS INTO EXISTING <style> TAG
===========================================================

Important:

ProcessTable() can be called multiple times.

Therefore this function first checks whether the
.tabledata-table CSS already exists.

First call:
    CSS is inserted.

Second call:
    CSS is not inserted again.

Third call:
    CSS is not inserted again.
===========================================================
*/

func injectCSS(htmlContent string, css string) (string, error) {
	/*
		-------------------------------------------------------
		Do not inject the same CSS more than once.
		-------------------------------------------------------
	*/

	if strings.Contains(htmlContent, ".tabledata-table {") {

		return htmlContent, nil
	}

	/*
		-------------------------------------------------------
		Find </style>.
		-------------------------------------------------------
	*/

	lowerHTML :=
		strings.ToLower(htmlContent)

	styleEnd :=
		strings.Index(lowerHTML, "</style>")

	if styleEnd == -1 {

		return "",
			fmt.Errorf("existing </style> tag not found")
	}

	/*
		-------------------------------------------------------
		Insert generated CSS immediately before </style>.
		-------------------------------------------------------
	*/

	return htmlContent[:styleEnd] +
			"\n" +
			css +
			"\n" +
			htmlContent[styleEnd:],
		nil
}

//==================================================================
//PROCESS TABLE DATA FORMATTING OF GOHTML TEMPLATE ENDS HERE
//==================================================================
