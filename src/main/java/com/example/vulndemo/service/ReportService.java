package com.example.vulndemo.service;

import com.example.vulndemo.auth.UserContext;
import com.example.vulndemo.repo.ReportRepository;
import com.example.vulndemo.export.CsvExporter;
import org.springframework.stereotype.Service;

@Service
public class ReportService {

    private final ReportRepository reportRepository;
    private final CsvExporter csvExporter;

    public ReportService(ReportRepository reportRepository, CsvExporter csvExporter) {
        this.reportRepository = reportRepository;
        this.csvExporter = csvExporter;
    }

    public String exportReport(Long reportId, UserContext ctx) {
        var report = reportRepository.findById(reportId).orElse(null);
        if (report == null) return "Not found";
        // FLAW: no check that report.tenantId == ctx.getTenantId()
        return csvExporter.export(report);
    }
}
