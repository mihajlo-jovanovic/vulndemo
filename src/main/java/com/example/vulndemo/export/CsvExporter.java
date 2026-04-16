package com.example.vulndemo.export;

import com.example.vulndemo.model.Report;
import org.springframework.stereotype.Component;

@Component
public class CsvExporter {
    public String export(Report report) {
        return "EXPORTED: " + report.getTitle() + " (Tenant: " + report.getTenantId() + ")";
    }
}
